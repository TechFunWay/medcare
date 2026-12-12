package medcare

import (
    "errors"
    "fmt"
    "math"
    "smallgo/server/utils"
    "sort"
    "strings"
    "time"

    "smallgo/server/audit"
    "smallgo/server/response"
    "smallgo/server/sysconfig"

    "github.com/gin-gonic/gin"
    "gorm.io/gorm"
)

// doseFixMaxEvents 单次更正的记录上限（做成变量便于用例覆盖超限分支）。
var doseFixMaxEvents = 5000

// 剂量更正历史出库与库存（REQ-MEDCARE-20261212-001）。
//
// 场景：计划「每次剂量」设小了（环孢素实际每次 2 粒、计划写 1 粒），每次打卡只扣 1 粒，
// 历史出库明细与实际吃的量长期对不上、库存虚高。改计划本身只影响未来（规则 5），
// 所以这里补一条**由用户显式确认**的历史更正：把该时间段内已完成记录的数量与出库流水
// 直接改成新剂量，并把批次余量与总库存一起调平。
//
// 三条硬口径（2026-12-12 用户定）：
//   1. 就地改写原来那条出库流水，不追加「更正」流水；原值快照留在 items，是撤销的唯一依据。
//   2. 补扣时批次不够 → 允许扣成负数（挂欠账批次），下次入库按正负相加自动补平。
//   3. 默认更正范围 = 计划开始日 ~ min(今天, 计划结束日) 内已出库的已完成记录。

// 剂量更正的业务错误：必须能被前端看到原文（复审 B6：裸 errors.New 会被 writeError 退化成 500「操作失败」）。
var (
    // ErrDoseFixTooMany 待更正记录超过单次上限。
    ErrDoseFixTooMany = errors.New("待更正记录超过单次上限")
    // ErrDoseFixNotRevertible 快照与当前数据对不上，撤销会算错账，必须拒绝并说明原因。
    ErrDoseFixNotRevertible = errors.New("历史出库已被后续操作改动，无法自动撤销")
)

const (
    doseFixEpsilon = 0.000001
)

// doseCorrectionInput 是保存计划时带过来的更正选择。缺省等价 keep_future（老客户端行为不变）。
type doseCorrectionInput struct {
    Action   string `json:"action"`
    Scope    string `json:"scope"`
    DateFrom string `json:"date_from"`
    DateTo   string `json:"date_to"`
}

// doseFixRow 一条候选历史事件与它实际出库的量。旧数量必须按实际扣减量算：
// 当年可能勾了「不扣库存」，或库存不足只扣了一部分，dose_amount 不等于真实出库量。
type doseFixRow struct {
    ID             uint    `gorm:"column:id"`
    LocalDate      string  `gorm:"column:local_date"`
    DoseAmount     float64 `gorm:"column:dose_amount"`
    DoseUnit       string  `gorm:"column:dose_unit"`
    OutQty         float64 `gorm:"column:out_qty"`
    MovementID     uint    `gorm:"column:movement_id"`
    MovementDelta  float64 `gorm:"column:movement_delta"`
    MovementReason string  `gorm:"column:movement_reason"`
}

// doseFixTrace 本次对一个事件动过的批次与 allocation 行，撤销按它逐条反做。
type doseFixTrace struct {
    // BatchDeltas 是本次从各批次取走的量（退回为负）。
    BatchDeltas []doseFixBatchDelta `json:"batch_deltas"`
    // CreatedAllocationIDs 本次新建的 allocation 行 id（撤销时删掉）。
    CreatedAllocationIDs []uint  `json:"created_allocation_ids"`
    Debt                 float64 `json:"debt"`
}

type doseFixBatchDelta struct {
    BatchID uint    `json:"batch_id"`
    Delta   float64 `json:"delta"`
}

// containsUint 判断切片是否含某个 id。
func containsUint(list []uint, v uint) bool {
    for _, x := range list {
        if x == v {
            return true
        }
    }
    return false
}

func isLocalDate(v string) bool {
    _, err := time.Parse("2006-01-02", strings.TrimSpace(v))
    return err == nil
}

// doseFixRange 解析更正区间，一律用北京时间 local_date 做闭区间比较（规则 3）。
func doseFixRange(plan Plan, scope, rawFrom, rawTo string) (string, string, error) {
    today := todayIn(plan.Timezone)
    to := today
    if plan.EndDate != "" && plan.EndDate < to {
        to = plan.EndDate
    }
    from := strings.TrimSpace(plan.StartDate)
    switch scope {
    case "", DoseFixScopePlan:
    case DoseFixScopeLast90, DoseFixScopeLast30:
        days := 90
        if scope == DoseFixScopeLast30 {
            days = 30
        }
        if base, err := time.ParseInLocation("2006-01-02", today, loadLocation(plan.Timezone)); err == nil {
            from = base.AddDate(0, 0, -days+1).Format("2006-01-02")
        }
    case DoseFixScopeCustom:
        rawFrom = strings.TrimSpace(rawFrom)
        rawTo = strings.TrimSpace(rawTo)
        if rawFrom == "" {
            return "", "", errors.New("请填写更正起始日期")
        }
        if !isLocalDate(rawFrom) {
            return "", "", errors.New("起始日期格式应为 YYYY-MM-DD")
        }
        if rawTo != "" {
            if !isLocalDate(rawTo) {
                return "", "", errors.New("结束日期格式应为 YYYY-MM-DD")
            }
            if rawTo < to {
                to = rawTo
            }
        }
        from = rawFrom
    default:
        return "", "", errors.New("更正范围无效")
    }
    if from == "" {
        from = to
    }
    if from > to {
        return "", "", errors.New("更正起始日期不能晚于结束日期")
    }
    return from, to, nil
}

// doseFixCandidates 取区间内已完成且真出库过的事件；查询一律带 book_id（规则 1）。
func doseFixCandidates(db *gorm.DB, bookID, planID, medicineID uint, from, to string) ([]doseFixRow, error) {
    var rows []doseFixRow
    err := db.Table("dose_events AS e").
        Select(`e.id, e.local_date, e.dose_amount, e.dose_unit,`+
            ` COALESCE((SELECT SUM(a.quantity) FROM stock_allocations a WHERE a.event_id = e.id AND a.reversed_at IS NULL), 0) AS out_qty,`+
            ` COALESCE((SELECT m.id FROM stock_movements m WHERE m.event_id = e.id AND m.book_id = e.book_id AND m.medicine_id = e.medicine_id AND m.type = 'out' ORDER BY m.id DESC LIMIT 1), 0) AS movement_id,`+
            ` COALESCE((SELECT m.quantity_delta FROM stock_movements m WHERE m.event_id = e.id AND m.book_id = e.book_id AND m.medicine_id = e.medicine_id AND m.type = 'out' ORDER BY m.id DESC LIMIT 1), 0) AS movement_delta,`+
            ` COALESCE((SELECT m.reason FROM stock_movements m WHERE m.event_id = e.id AND m.book_id = e.book_id AND m.medicine_id = e.medicine_id AND m.type = 'out' ORDER BY m.id DESC LIMIT 1), '') AS movement_reason`).
        Where("e.book_id = ? AND e.plan_id = ? AND e.medicine_id = ? AND e.status = ? AND e.local_date >= ? AND e.local_date <= ?", bookID, planID, medicineID, EventDone, from, to).
        Order("e.scheduled_at ASC, e.id ASC").Limit(doseFixMaxEvents + 1).Scan(&rows).Error
    return rows, err
}

// loadDoseFixBatches 按 FEFO 取该药全部批次（与 deductFEFO 同排序口径）。
func loadDoseFixBatches(db *gorm.DB, bookID, medicineID uint) ([]MedicineBatch, error) {
    var batches []MedicineBatch
    err := db.Where("book_id = ? AND medicine_id = ?", bookID, medicineID).
        Order("CASE WHEN expiry_date = '' THEN 1 ELSE 0 END, expiry_date ASC, received_at ASC, id ASC").Find(&batches).Error
    return batches, err
}

// doseFixAvailable 未过期批次的可用余量之和；无有效期视为不过期（与 deductFEFO 一致）。
func doseFixAvailable(batches []MedicineBatch, today string) float64 {
    total := 0.0
    for _, b := range batches {
        if b.ExpiryDate != "" && b.ExpiryDate < today {
            continue
        }
        if b.QuantityRemaining > 0 {
            total += b.QuantityRemaining
        }
    }
    return total
}

// doseFixBatchOption FEFO 顺序下的可用批次（弹窗说明补扣会从哪批先出）。
type doseFixBatchOption struct {
    BatchNo    string  `json:"batch_no"`
    ExpiryDate string  `json:"expiry_date"`
    Remaining  float64 `json:"remaining"`
}

// doseFixScopeOption 弹窗范围选择器的一项，条数与差额都由服务端算好。
type doseFixScopeOption struct {
    Key    string  `json:"key"`
    Label  string  `json:"label"`
    From   string  `json:"date_from"`
    To     string  `json:"date_to"`
    Events int     `json:"events"`
    Delta  float64 `json:"delta"`
}

// doseFixPreviewDTO 是「剂量更正」弹窗要的全部数字。前端不许自己估算。
type doseFixPreviewDTO struct {
    PromptRequired   bool    `json:"prompt_required"`
    Reason           string  `json:"reason,omitempty"`
    DoseBeforeAmount float64 `json:"dose_before_amount"`
    DoseBeforeUnit   string  `json:"dose_before_unit"`
    DoseAfterAmount  float64 `json:"dose_after_amount"`
    DoseAfterUnit    string  `json:"dose_after_unit"`
    UnitChanged      bool    `json:"unit_changed"`
    MedicineID       uint    `json:"medicine_id"`
    MedicineName     string  `json:"medicine_name"`
    StockUnit        string  `json:"stock_unit"`
    Scope            string  `json:"scope"`
    DateFrom         string  `json:"date_from"`
    DateTo           string  `json:"date_to"`
    PlanStartDate    string  `json:"plan_start_date"`
    PlanEndDate      string  `json:"plan_end_date"`
    EventCount       int     `json:"event_count"`
    // MaxEvents 是单次更正的记录上限；超过时 preview 返回 reason=too_many，
    // 前端必须引导用户缩小范围，而不是让用户点了「更正」之后吃一个 500（复审 B5）。
    MaxEvents         int                  `json:"max_events"`
    DeltaTotal        float64              `json:"delta_total"`
    StockBefore       float64              `json:"stock_before"`
    StockAfter        float64              `json:"stock_after"`
    Debt              float64              `json:"debt"`
    SkippedNoMovement int                  `json:"skipped_no_movement"`
    // 弹窗必须解释「为什么不是全部记录都被改了」与「补扣从哪批药出」，
    // 这些数字只能服务端给，前端不许自己估（REQ 的 R2）。
    SkippedMissed int `json:"skipped_missed"`
    SkippedSkipped int `json:"skipped_skipped"`
    PendingCount int `json:"pending_count"`
    Batches []doseFixBatchOption `json:"batches"`
    PartialEvents     int                  `json:"partial_events"`
    Scopes            []doseFixScopeOption `json:"scopes"`
}

// doseFixStat 对一批候选事件做汇总，供 preview 与三个范围选项复用。
type doseFixStat struct {
    Events  int
    Delta   float64
    NoMove  int
    Partial int
}

func doseFixStatOf(rows []doseFixRow, newAmount float64) doseFixStat {
    var s doseFixStat
    for _, r := range rows {
        if r.OutQty <= doseFixEpsilon {
            s.NoMove++
            continue
        }
        if math.Abs(r.OutQty-r.DoseAmount) > doseFixEpsilon {
            s.Partial++
        }
        delta := newAmount - r.OutQty
        if math.Abs(delta) <= doseFixEpsilon {
            continue
        }
        s.Events++
        s.Delta += delta
    }
    return s
}

// doseFixPromptEnabled 读业务配置：never 时整个提示不出现，行为与今天完全一致。
func doseFixPromptEnabled(db *gorm.DB) bool {
    // 系统级配置存在 user_id = 0 这一行，传当前用户 id 会永远 ErrRecordNotFound，
    // 于是 never 永远失效（复审 B1：fail-open 反而把管理员的关闭意图吞掉）。
    val, err := sysconfig.GetConfig(db, "medcare_dose_change_correction_prompt", 0)
    if err != nil {
        return true
    }
    return strings.TrimSpace(val) != "never"
}

// buildDoseFixPreview 算出更正影响预览；只读，不写任何数据。
// newMedicineID > 0 表示用户在这次保存里还把计划换绑到另一个药品：历史事件挂在旧药上，
// 跨药更正会把两个药的账搅在一起，直接不提示（reason=medicine_changed）。
func buildDoseFixPreview(db *gorm.DB, plan Plan, newAmount float64, newUnit, scope, rawFrom, rawTo string, canFix bool, newMedicineID uint) (doseFixPreviewDTO, error) {
    out := doseFixPreviewDTO{
        DoseBeforeAmount: plan.DoseAmount,
        DoseBeforeUnit:   plan.DoseUnit,
        DoseAfterAmount:  newAmount,
        DoseAfterUnit:    newUnit,
        Scope:            scope,
        PlanStartDate:    plan.StartDate,
        PlanEndDate:      plan.EndDate,
    }
    if newUnit != "" && plan.DoseUnit != "" && newUnit != plan.DoseUnit {
        out.UnitChanged = true
    }
    from, to, err := doseFixRange(plan, scope, rawFrom, rawTo)
    if err != nil {
        return out, err
    }
    out.DateFrom, out.DateTo = from, to
    var med Medicine
    if err := db.Where("id = ? AND book_id = ?", plan.MedicineID, plan.BookID).First(&med).Error; err != nil {
        return out, ErrNotFound
    }
    out.MedicineID, out.MedicineName, out.StockUnit, out.StockBefore = med.ID, med.Name, med.Unit, med.StockQuantity
    rows, err := doseFixCandidates(db, plan.BookID, plan.ID, plan.MedicineID, from, to)
    if err != nil {
        return out, err
    }
    stat := doseFixStatOf(rows, newAmount)
    out.EventCount, out.DeltaTotal, out.SkippedNoMovement, out.PartialEvents = stat.Events, stat.Delta, stat.NoMove, stat.Partial
    // 同区间的漏服/跳过/待用药不参与更正，但必须报条数：否则用户会奇怪「132 次怎么只改 124 次」（R2）。
    for _, item := range []struct {
        dst *int
        key string
    }{{&out.SkippedMissed, EventMissed}, {&out.SkippedSkipped, EventSkipped}, {&out.PendingCount, EventPending}} {
        var n int64
        if err := db.Model(&DoseEvent{}).Where("book_id = ? AND plan_id = ? AND status = ? AND local_date >= ? AND local_date <= ?", plan.BookID, plan.ID, item.key, from, to).Count(&n).Error; err != nil {
            return out, err
        }
        *item.dst = int(n)
    }
    out.MaxEvents = doseFixMaxEvents
    out.StockAfter = med.StockQuantity - stat.Delta
    if stat.Delta > 0 {
        batches, berr := loadDoseFixBatches(db, plan.BookID, med.ID)
        if berr != nil {
            return out, berr
        }
        if gap := stat.Delta - doseFixAvailable(batches, todayIn(plan.Timezone)); gap > doseFixEpsilon {
            out.Debt = gap
        }
        today := todayIn(plan.Timezone)
        for _, b := range batches {
            if b.ExpiryDate != "" && b.ExpiryDate < today {
                continue
            }
            if b.QuantityRemaining <= doseFixEpsilon {
                continue
            }
            if len(out.Batches) >= 3 {
                break
            }
            name := strings.TrimSpace(b.BatchNo)
            if name == "" {
                name = "无批号"
            }
            out.Batches = append(out.Batches, doseFixBatchOption{BatchNo: name, ExpiryDate: b.ExpiryDate, Remaining: b.QuantityRemaining})
        }
    }
    // 三个常用范围的真实数字，弹窗直接渲染成可点选项。
    for _, opt := range []struct{ key, label string }{
        {DoseFixScopePlan, "计划时段内已出库"},
        {DoseFixScopeLast90, "最近 90 天"},
        {DoseFixScopeLast30, "最近 30 天"},
    } {
        of, ot, oerr := doseFixRange(plan, opt.key, "", "")
        if oerr != nil || (of == from && ot == to) {
            continue
        }
        orows, err := doseFixCandidates(db, plan.BookID, plan.ID, plan.MedicineID, of, ot)
        if err != nil {
            return out, err
        }
        os := doseFixStatOf(orows, newAmount)
        out.Scopes = append(out.Scopes, doseFixScopeOption{Key: opt.key, Label: opt.label, From: of, To: ot, Events: os.Events, Delta: os.Delta})
    }
    switch {
    case newMedicineID > 0 && newMedicineID != plan.MedicineID:
        out.Reason = "medicine_changed"
    case !canFix:
        out.Reason = "permission"
    case !doseFixPromptEnabled(db):
        out.Reason = "config_never"
    case math.Abs(newAmount-plan.DoseAmount) <= doseFixEpsilon && !out.UnitChanged:
        out.Reason = "dose_unchanged"
    case out.UnitChanged:
        out.Reason = "unit_changed"
    case out.EventCount > doseFixMaxEvents:
        out.Reason = "too_many"
    case out.EventCount == 0:
        out.Reason = "no_history"
    default:
        out.PromptRequired = true
    }
    return out, nil
}

// doseFixShift 一条「从某条流水起，余量链条平移多少」的指令。
type doseFixShift struct {
    FromMovementID uint
    Delta          float64
}

// applyDoseFixShift 把「从某条流水起余量要平移」的指令分段执行：
// 同药品按 id 升序切成若干段，每段一条 UPDATE，一条流水在一次更正里只被写一次，
// 不会出现「逐条更正 × 逐条平移」的平方级写放大。
func applyDoseFixShift(tx *gorm.DB, bookID, medicineID uint, shifts []doseFixShift) error {
    if len(shifts) == 0 {
        return nil
    }
    sort.Slice(shifts, func(i, j int) bool { return shifts[i].FromMovementID < shifts[j].FromMovementID })
    merged := make([]doseFixShift, 0, len(shifts))
    for _, s := range shifts {
        if math.Abs(s.Delta) <= doseFixEpsilon {
            continue
        }
        if n := len(merged); n > 0 && merged[n-1].FromMovementID == s.FromMovementID {
            merged[n-1].Delta += s.Delta
            continue
        }
        merged = append(merged, s)
    }
    cum := 0.0
    for i, s := range merged {
        cum += s.Delta
        q := tx.Model(&StockMovement{}).Where("book_id = ? AND medicine_id = ? AND id >= ? AND entry_source IN ?", bookID, medicineID, s.FromMovementID, []string{StockEntryCompletion, StockEntryReturn})
        if i+1 < len(merged) {
            q = q.Where("id < ?", merged[i+1].FromMovementID)
        }
        if err := q.UpdateColumn("quantity_after", gorm.Expr("quantity_after - ?", cum)).Error; err != nil {
            return err
        }
    }
    return nil
}

// doseFixPool 把批次余量搬进内存做 FEFO 分摊，结束时一次性写回，
// 避免逐条更正 × 逐批次 Save 的写放大。
type doseFixPool struct {
    order  []uint
    exp    map[uint]string
    rem    map[uint]float64
    orig   map[uint]float64
    debtID uint
    note   string
}

func newDoseFixPool(batches []MedicineBatch) *doseFixPool {
    p := &doseFixPool{order: make([]uint, 0, len(batches)), exp: map[uint]string{}, rem: map[uint]float64{}, orig: map[uint]float64{}}
    for _, b := range batches {
        p.order = append(p.order, b.ID)
        p.exp[b.ID] = b.ExpiryDate
        p.rem[b.ID] = b.QuantityRemaining
        p.orig[b.ID] = b.QuantityRemaining
        // 只认「批号相同且从未入库过」的批次当欠账载体：否则用户手动录一批名字撞车的真药，
        // 负数就会被挂到真药批次上（复审 M6）。
        if b.BatchNo == BatchNoDoseDebt && b.QuantityInitial == 0 && p.debtID == 0 {
            p.debtID = b.ID
        }
    }
    return p
}

// available 未过期批次可用余量（与 deductFEFO 同口径：过期批次不参与扣减）。
func (p *doseFixPool) available(today string) float64 {
    total := 0.0
    for _, id := range p.order {
        if e := p.exp[id]; e != "" && e < today {
            continue
        }
        if p.rem[id] > doseFixEpsilon {
            total += p.rem[id]
        }
    }
    return total
}

// take 按 FEFO 取走 required，返回每批次实际取走的量与没取到的缺口。
func (p *doseFixPool) take(required float64, today string) ([]doseFixBatchDelta, float64) {
    takes := make([]doseFixBatchDelta, 0, 4)
    need := required
    for i := range p.order {
        if need <= doseFixEpsilon {
            break
        }
        id := p.order[i]
        if e := p.exp[id]; e != "" && e < today {
            continue
        }
        if p.rem[id] <= doseFixEpsilon {
            continue
        }
        give := math.Min(p.rem[id], need)
        p.rem[id] -= give
        need -= give
        takes = append(takes, doseFixBatchDelta{BatchID: id, Delta: give})
    }
    return takes, need
}

// ensureDebt 建出（或复用）承载负数的欠账批次。
// 不能借 takeDebt(0) 顺手建：那条路对 qty<=eps 直接 return，批次根本不会被创建，
// 退回量会落进 map 的 0 号 key 被静默丢弃（复审 B3）。
func (p *doseFixPool) ensureDebt(tx *gorm.DB, bookID, medicineID, actorID uint, now time.Time) error {
    if p.debtID != 0 {
        return nil
    }
    batch := MedicineBatch{BookID: bookID, MedicineID: medicineID, BatchNo: BatchNoDoseDebt,
        QuantityInitial: 0, QuantityRemaining: 0, ReceivedAt: now, CreatedBy: actorID,
        Note: "计划剂量更正的差额挂账：不足部分记为负数，下次入库自动正负相抵。"}
    if err := tx.Create(&batch).Error; err != nil {
        return err
    }
    p.debtID = batch.ID
    p.order = append(p.order, batch.ID)
    p.exp[batch.ID] = ""
    p.orig[batch.ID] = 0
    return nil
}

// takeDebt 把取不到的缺口挂到「剂量更正欠账」批次上（允许为负），下次入库正负相抵。
func (p *doseFixPool) takeDebt(tx *gorm.DB, bookID, medicineID, actorID uint, qty float64, now time.Time) (doseFixBatchDelta, error) {
    if qty <= doseFixEpsilon {
        return doseFixBatchDelta{}, nil
    }
    if err := p.ensureDebt(tx, bookID, medicineID, actorID, now); err != nil {
        return doseFixBatchDelta{}, err
    }
    p.rem[p.debtID] -= qty
    return doseFixBatchDelta{BatchID: p.debtID, Delta: qty}, nil
}

// giveBack 把量退回批次：优先退回原批次，批次没了就退到欠账批次（等价于总库存回升）。
func (p *doseFixPool) giveBack(tx *gorm.DB, bookID, medicineID, actorID uint, batchID uint, qty float64, today string, now time.Time) (doseFixBatchDelta, error) {
    if qty <= doseFixEpsilon {
        return doseFixBatchDelta{}, nil
    }
    if _, ok := p.rem[batchID]; ok {
        p.rem[batchID] += qty
        return doseFixBatchDelta{BatchID: batchID, Delta: -qty}, nil
    }
    if err := p.ensureDebt(tx, bookID, medicineID, actorID, now); err != nil {
        return doseFixBatchDelta{}, err
    }
    p.rem[p.debtID] += qty
    return doseFixBatchDelta{BatchID: p.debtID, Delta: -qty}, nil
}

// flush 一次性写回被改动的批次余量。
func (p *doseFixPool) flush(tx *gorm.DB, bookID uint, now time.Time) error {
    for id := range p.rem {
        if !containsUint(p.order, id) {
            // 宁可报错也不能把退回量丢在没人写的 key 上（复审 B3：丢一次就永久对不上）。
            return fmt.Errorf("剂量更正中止：批次 %d 已不属于该药品，请先在库存里处理该记录", id)
        }
    }
    for _, id := range p.order {
        if math.Abs(p.rem[id]-p.orig[id]) <= doseFixEpsilon {
            continue
        }
        if err := tx.Model(&MedicineBatch{}).Where("id = ? AND book_id = ?", id, bookID).
            UpdateColumns(map[string]interface{}{"quantity_remaining": p.rem[id], "updated_at": now}).Error; err != nil {
            return err
        }
    }
    // 欠账批次即使归零也保留：可能还有 allocation 行指向它，删掉会让那条记录的「撤销完成」永久报错（复审 L5）。
    return nil
}

const doseFixMark = "（剂量更正"

// doseFixReason 生成/刷新出库流水上的更正说明，重复更正不会把标记越叠越长。
func doseFixReason(base string, oldQty, newQty float64) string {
    // 只剥掉我们自己追加的那一段（以「）」结尾），避免把用户原文里恰好出现的「（剂量更正」一起吃掉（复审 L4）。
    if i := strings.Index(base, doseFixMark); i >= 0 {
        if j := strings.Index(base[i:], "）"); j >= 0 {
            base = strings.TrimSpace(base[:i] + base[i+j+1:])
        } else {
            base = strings.TrimSpace(base[:i])
        }
    }
    if base == "" {
        base = "用药完成"
    }
    return base + fmt.Sprintf("%s %g → %g）", doseFixMark, oldQty, newQty)
}

// applyDoseFix 在调用方事务内执行历史出库更正：改写已完成记录的数量、原出库流水、
// 批次余量与总库存，并写下可撤销的快照。返回的 EventCount 为 0 表示无需更正（幂等）。
func applyDoseFix(tx *gorm.DB, plan Plan, oldAmount float64, oldUnit string, req doseFixRequest, actorID uint) (PlanDoseCorrection, error) {
    var corr PlanDoseCorrection
    from, to, err := doseFixRange(plan, req.Scope, req.DateFrom, req.DateTo)
    if err != nil {
        return corr, err
    }
    if req.UseRange {
        // 用用户看过并确认的那段区间。这里**不再**用新计划的疗程重新收窄：
        // 同一次保存里既改剂量又改起止日期时，重算会让用户确认的条数与实际范围不一致（复审 M3）。
        // 只保留「不能改到明天以后」这一条硬约束。
        from, to = req.DateFrom, req.DateTo
        if to == "" || to > todayIn(plan.Timezone) {
            to = todayIn(plan.Timezone)
        }
        if from > to {
            return corr, fmt.Errorf("%w：更正区间无效，请重新预览", ErrDoseFixTooMany)
        }
    }
    var med Medicine
    if err := tx.Where("id = ? AND book_id = ?", plan.MedicineID, plan.BookID).First(&med).Error; err != nil {
        return corr, ErrNotFound
    }
    newAmount := plan.DoseAmount
    rows, err := doseFixCandidates(tx, plan.BookID, plan.ID, plan.MedicineID, from, to)
    if err != nil {
        return corr, err
    }
    stat := doseFixStatOf(rows, newAmount)
    if stat.Events == 0 {
        return corr, nil
    }
    if stat.Events > doseFixMaxEvents {
        return corr, fmt.Errorf("%w：该区间待更正 %d 条，超过单次上限 %d 条，请缩小时间范围", ErrDoseFixTooMany, stat.Events, doseFixMaxEvents)
    }
    batches, err := loadDoseFixBatches(tx, plan.BookID, med.ID)
    if err != nil {
        return corr, err
    }
    pool := newDoseFixPool(batches)
    // 时区一律取计划自己的：getBook 失败时不能用零值本算「今天」，否则跨日边界会算错区间（复审 L2）。
    today := todayIn(plan.Timezone)
    now := nowUTC()
    corr = PlanDoseCorrection{BookID: plan.BookID, PlanID: plan.ID, MedicineID: med.ID, ActorUserID: actorID,
        DoseBeforeAmount: oldAmount, DoseBeforeUnit: oldUnit, DoseAfterAmount: newAmount, DoseAfterUnit: plan.DoseUnit,
        Scope: req.Scope, DateFrom: from, DateTo: to, Status: DoseFixApplied, StockBefore: med.StockQuantity,
        SkippedNoMovement: stat.NoMove, Note: "在修改用药计划时经用户确认更正", CreatedAt: now, UpdatedAt: now}
    if err := tx.Create(&corr).Error; err != nil {
        return PlanDoseCorrection{}, err
    }
    var shifts []doseFixShift
    var items []PlanDoseCorrectionItem
    deltaTotal, debtTotal := 0.0, 0.0
    for _, row := range rows {
        if row.OutQty <= doseFixEpsilon {
            continue // 当年勾了「不扣库存」：没有出库量可改，保持原样（§10-4）
        }
        delta := newAmount - row.OutQty
        if math.Abs(delta) <= doseFixEpsilon {
            continue // 已经等于新剂量：幂等，重复提交不叠加（§10-12）
        }
        if row.MovementID == 0 {
            continue // 有 allocation 却找不到出库流水，属数据异常，不改
        }
        var oldAllocs []StockAllocation
        if err := tx.Where("event_id = ? AND book_id = ? AND reversed_at IS NULL", row.ID, plan.BookID).
            Order("id ASC").Find(&oldAllocs).Error; err != nil {
            return PlanDoseCorrection{}, err
        }
        trace := doseFixTrace{BatchDeltas: make([]doseFixBatchDelta, 0, 4), CreatedAllocationIDs: make([]uint, 0, 4)}
        if delta > 0 {
            takes, need := pool.take(delta, today)
            if need > doseFixEpsilon {
                debt, derr := pool.takeDebt(tx, plan.BookID, med.ID, actorID, need, now)
                if derr != nil {
                    return PlanDoseCorrection{}, derr
                }
                takes = append(takes, debt)
                debtTotal += need
                trace.Debt = need
            }
            for _, t := range takes {
                alloc := StockAllocation{BookID: plan.BookID, EventID: row.ID, BatchID: t.BatchID,
                    Quantity: t.Delta, MovementID: row.MovementID, CreatedAt: now}
                if err := tx.Create(&alloc).Error; err != nil {
                    return PlanDoseCorrection{}, err
                }
                trace.CreatedAllocationIDs = append(trace.CreatedAllocationIDs, alloc.ID)
            }
            trace.BatchDeltas = append(trace.BatchDeltas, takes...)
        } else {
            // 退回：按该事件原有 allocation 逆序还回原批次（§10-2/8）。
            need := -delta
            for i := len(oldAllocs) - 1; i >= 0 && need > doseFixEpsilon; i-- {
                a := oldAllocs[i]
                give := math.Min(a.Quantity, need)
                d, gerr := pool.giveBack(tx, plan.BookID, med.ID, actorID, a.BatchID, give, today, now)
                if gerr != nil {
                    return PlanDoseCorrection{}, gerr
                }
                trace.BatchDeltas = append(trace.BatchDeltas, d)
                if give >= a.Quantity-doseFixEpsilon {
                    if err := tx.Delete(&StockAllocation{}, a.ID).Error; err != nil {
                        return PlanDoseCorrection{}, err
                    }
                } else if err := tx.Model(&StockAllocation{}).Where("id = ? AND book_id = ?", a.ID, plan.BookID).UpdateColumn("quantity", a.Quantity-give).Error; err != nil {
                    return PlanDoseCorrection{}, err
                }
                need -= give
            }
            if need > doseFixEpsilon {
                d, gerr := pool.giveBack(tx, plan.BookID, med.ID, actorID, 0, need, today, now)
                if gerr != nil {
                    return PlanDoseCorrection{}, gerr
                }
                trace.BatchDeltas = append(trace.BatchDeltas, d)
            }
        }
        var mv StockMovement
        if err := tx.Where("id = ? AND book_id = ?", row.MovementID, plan.BookID).First(&mv).Error; err != nil {
            return PlanDoseCorrection{}, ErrNotFound
        }
        if err := tx.Model(&StockMovement{}).Where("id = ? AND book_id = ?", mv.ID, plan.BookID).
            UpdateColumns(map[string]interface{}{
                "quantity_delta": -newAmount,
                "reason":         doseFixReason(mv.Reason, row.OutQty, newAmount),
                "corrected_at":   now,
            }).Error; err != nil {
            return PlanDoseCorrection{}, err
        }
        shifts = append(shifts, doseFixShift{FromMovementID: mv.ID, Delta: delta})
        if err := tx.Model(&DoseEvent{}).Where("id = ? AND book_id = ?", row.ID, plan.BookID).
            UpdateColumns(map[string]interface{}{
                "dose_amount": newAmount, "dose_unit": plan.DoseUnit, "dose_corrected_at": now,
                "dose_correction_id": corr.ID, "version": gorm.Expr("version + 1"), "updated_at": now,
            }).Error; err != nil {
            return PlanDoseCorrection{}, err
        }
        items = append(items, PlanDoseCorrectionItem{CorrectionID: corr.ID, BookID: plan.BookID, EventID: row.ID,
            MovementID: mv.ID, OldAmount: row.OutQty, NewAmount: newAmount, Delta: delta,
            OldEventDoseAmount: row.DoseAmount, OldEventDoseUnit: row.DoseUnit,
            OldMovementDelta: mv.QuantityDelta, OldMovementReason: mv.Reason,
            OldAllocationsJSON: encodeJSON(oldAllocs), NewAllocationsJSON: encodeJSON(trace), CreatedAt: now})
        deltaTotal += delta
    }
    if len(items) == 0 {
        // 全部记录都已是新剂量：删掉这条空更正，保持幂等与预览一致。
        if err := tx.Delete(&PlanDoseCorrection{}, corr.ID).Error; err != nil {
            return PlanDoseCorrection{}, err
        }
        return PlanDoseCorrection{}, nil
    }
    if err := tx.CreateInBatches(&items, 200).Error; err != nil {
        return PlanDoseCorrection{}, err
    }
    if err := pool.flush(tx, plan.BookID, now); err != nil {
        return PlanDoseCorrection{}, err
    }
    if err := applyDoseFixShift(tx, plan.BookID, med.ID, shifts); err != nil {
        return PlanDoseCorrection{}, err
    }
    updateMedicineStock(tx, plan.BookID, med.ID)
    var after Medicine
    if err := tx.Where("id = ? AND book_id = ?", med.ID, plan.BookID).First(&after).Error; err == nil {
        corr.StockAfter = after.StockQuantity
    }
    corr.EventCount, corr.DeltaTotal, corr.Debt = len(items), deltaTotal, debtTotal
    if err := tx.Save(&corr).Error; err != nil {
        return PlanDoseCorrection{}, err
    }
    adj := PlanAdjustment{BookID: plan.BookID, PlanID: plan.ID, ActorUserID: actorID, AdjustmentType: AdjSelf,
        Scope: ScopePlanDoseFix, EffectiveAt: now, CreatedAt: now,
        Note:       fmt.Sprintf("剂量 %g → %g，更正 %d 条历史出库", oldAmount, newAmount, len(items)),
        BeforeJSON: encodeJSON(gin.H{"dose_amount": plan.DoseAmount, "dose_unit": plan.DoseUnit, "correction_id": corr.ID, "date_from": from, "date_to": to}),
        AfterJSON:  encodeJSON(gin.H{"dose_amount": newAmount, "dose_unit": plan.DoseUnit, "event_count": len(items), "delta_total": deltaTotal, "debt": debtTotal})}
    return corr, tx.Create(&adj).Error
}

// undoDoseFix 按 items 快照逐条反向还原：批次余量、allocation 行、原出库流水与事件剂量。
// 原流水是被就地改写的，所以撤销只能靠快照；快照对不上（记录又被改过）就拒绝，绝不盲抹。
func undoDoseFix(tx *gorm.DB, corr *PlanDoseCorrection, expectPlanVersion uint) error {
    var items []PlanDoseCorrectionItem
    if err := tx.Where("correction_id = ? AND book_id = ?", corr.ID, corr.BookID).Order("id DESC").Find(&items).Error; err != nil {
        return err
    }
    batches, err := loadDoseFixBatches(tx, corr.BookID, corr.MedicineID)
    if err != nil {
        return err
    }
    pool := newDoseFixPool(batches)
    var corrPlan Plan
    if err := tx.Where("id = ? AND book_id = ?", corr.PlanID, corr.BookID).First(&corrPlan).Error; err != nil {
        return ErrNotFound
    }
    if expectPlanVersion > 0 && expectPlanVersion != corrPlan.Version {
        // 预览到撤销之间计划又被改过：让前端刷新重新确认，不能拿旧数字改账（§8 双乐观锁）。
        return ErrVersionConflict
    }
    today := todayIn(corrPlan.Timezone)
    now := nowUTC()
    var shifts []doseFixShift
    for _, item := range items {
        var mv StockMovement
        if err := tx.Where("id = ? AND book_id = ?", item.MovementID, corr.BookID).First(&mv).Error; err != nil {
            return fmt.Errorf("%w：原来的出库流水已不存在，请到库存里手工盘点", ErrDoseFixNotRevertible)
        }
        if math.Abs(mv.QuantityDelta+item.NewAmount) > doseFixEpsilon {
            return fmt.Errorf("%w：这条用药记录在更正之后又被改动过，请改用手工盘点", ErrDoseFixNotRevertible)
        }
        // 只校验流水不够：撤销完成后分摊会被整体冲销（reversed_at 回填），
        // 此时若按快照硬回滚会凭空造出一条实扣分摊、库存虚增（复审 B4）。
        var live []StockAllocation
        if err := tx.Where("event_id = ? AND book_id = ? AND reversed_at IS NULL", item.EventID, corr.BookID).Find(&live).Error; err != nil {
            return err
        }
        liveTotal := 0.0
        for _, a := range live {
            liveTotal += a.Quantity
        }
        if math.Abs(liveTotal-item.NewAmount) > doseFixEpsilon {
            return fmt.Errorf("%w：这条记录当前的出库量与更正快照不一致（可能撤销过完成），请改用手工盘点", ErrDoseFixNotRevertible)
        }
        var evState DoseEvent
        if err := tx.Where("id = ? AND book_id = ?", item.EventID, corr.BookID).First(&evState).Error; err != nil {
            return ErrNotFound
        }
        if evState.Status != EventDone {
            return fmt.Errorf("%w：这条用药记录已不是「已完成」状态，请先处理该记录再撤销", ErrDoseFixNotRevertible)
        }
        var trace doseFixTrace
        if err := decodeJSON(item.NewAllocationsJSON, &trace); err != nil {
            return err
        }
        // 1) 先删掉这次更正新建的 allocation 行，再按快照把原有行还原。
        if len(trace.CreatedAllocationIDs) > 0 {
            if err := tx.Where("id IN ? AND book_id = ?", trace.CreatedAllocationIDs, corr.BookID).Delete(&StockAllocation{}).Error; err != nil {
                return err
            }
        }
        var oldAllocs []StockAllocation
        if err := decodeJSON(item.OldAllocationsJSON, &oldAllocs); err != nil {
            return err
        }
        for i := range oldAllocs {
            oldAllocs[i].BookID = corr.BookID
            if err := tx.Save(&oldAllocs[i]).Error; err != nil {
                return err
            }
        }
        // 2) 批次余量反做：当时取走的加回去，当时退回的再取走。
        for _, d := range trace.BatchDeltas {
            if math.Abs(d.Delta) <= doseFixEpsilon {
                continue
            }
            if d.Delta > 0 {
                if _, ok := pool.rem[d.BatchID]; ok {
                    pool.rem[d.BatchID] += d.Delta
                    continue
                }
                if _, err := pool.giveBack(tx, corr.BookID, corr.MedicineID, corr.ActorUserID, 0, d.Delta, today, now); err != nil {
                    return err
                }
                continue
            }
            back := -d.Delta
            if _, ok := pool.rem[d.BatchID]; !ok {
                return fmt.Errorf("%w：更正时退回过的批次已不存在，无法自动撤销，请手工盘点", ErrDoseFixNotRevertible)
            }
            if pool.rem[d.BatchID]+doseFixEpsilon < back {
                return fmt.Errorf("%w：该批次余量已被后续用药消耗，请先补入库再撤销", ErrDoseFixNotRevertible)
            }
            pool.rem[d.BatchID] -= back
        }
        // 3) 原出库流水的数值与文案还原。
        if err := tx.Model(&StockMovement{}).Where("id = ? AND book_id = ?", mv.ID, corr.BookID).
            UpdateColumns(map[string]interface{}{"quantity_delta": item.OldMovementDelta, "reason": item.OldMovementReason, "corrected_at": nil}).Error; err != nil {
            return err
        }
        shifts = append(shifts, doseFixShift{FromMovementID: mv.ID, Delta: -item.Delta})
        // 4) 事件剂量与「已更正」标记还原。
        if err := tx.Model(&DoseEvent{}).Where("id = ? AND book_id = ?", item.EventID, corr.BookID).
            UpdateColumns(map[string]interface{}{"dose_amount": item.OldEventDoseAmount, "dose_unit": item.OldEventDoseUnit,
                "dose_corrected_at": nil, "dose_correction_id": nil, "version": gorm.Expr("version + 1"), "updated_at": now}).Error; err != nil {
            return err
        }
    }
    if err := pool.flush(tx, corr.BookID, now); err != nil {
        return err
    }
    if err := applyDoseFixShift(tx, corr.BookID, corr.MedicineID, shifts); err != nil {
        return err
    }
    updateMedicineStock(tx, corr.BookID, corr.MedicineID)
    // StockAfter 保留「更正时」的快照（如 25 → 20），撤销时不改写：
    // 覆写成还原值会让调整记录显示「库存 25 → 25」，把审计留痕抹平（30 ARM 验收反馈）。
    // 撤销后的库存本就等于 StockBefore，前端用「已撤销」徽标表达状态即可。
    corr.Status = DoseFixReverted
    corr.RevertedAt = &now
    corr.UpdatedAt = now
    return tx.Save(corr).Error
}

// doseFixDTO 一条更正记录：计划详情「调整记录」与撤销入口共用。
type doseFixDTO struct {
    ID             uint       `json:"id"`
    PlanID         uint       `json:"plan_id"`
    PlanTitle      string     `json:"plan_title"`
    MedicineID     uint       `json:"medicine_id"`
    MedicineName   string     `json:"medicine_name"`
    Unit           string     `json:"unit"`
    DoseBefore     float64    `json:"dose_before_amount"`
    DoseBeforeUnit string     `json:"dose_before_unit"`
    DoseAfter      float64    `json:"dose_after_amount"`
    DoseAfterUnit  string     `json:"dose_after_unit"`
    Scope          string     `json:"scope"`
    DateFrom       string     `json:"date_from"`
    DateTo         string     `json:"date_to"`
    EventCount     int        `json:"event_count"`
    DeltaTotal     float64    `json:"delta_total"`
    Debt           float64    `json:"debt"`
    StockBefore    float64    `json:"stock_before"`
    StockAfter     float64    `json:"stock_after"`
    Status         string     `json:"status"`
    Note           string     `json:"note"`
    ActorName      string     `json:"actor_name"`
    CreatedAt      time.Time  `json:"created_at"`
    RevertedAt     *time.Time `json:"reverted_at,omitempty"`
}

func doseFixToDTO(db *gorm.DB, row PlanDoseCorrection) doseFixDTO {
    out := doseFixDTO{
        ID: row.ID, PlanID: row.PlanID, MedicineID: row.MedicineID, Unit: row.DoseAfterUnit,
        DoseBefore: row.DoseBeforeAmount, DoseBeforeUnit: row.DoseBeforeUnit,
        DoseAfter: row.DoseAfterAmount, DoseAfterUnit: row.DoseAfterUnit, Scope: row.Scope,
        DateFrom: row.DateFrom, DateTo: row.DateTo, EventCount: row.EventCount, DeltaTotal: row.DeltaTotal,
        Debt: row.Debt, StockBefore: row.StockBefore, StockAfter: row.StockAfter, Status: row.Status,
        Note: row.Note, ActorName: userNameOrEmpty(db, row.ActorUserID), CreatedAt: row.CreatedAt, RevertedAt: row.RevertedAt,
    }
    var plan Plan
    if err := db.Where("id = ? AND book_id = ?", row.PlanID, row.BookID).First(&plan).Error; err == nil {
        out.PlanTitle = plan.Title
    }
    var med Medicine
    if err := db.Where("id = ? AND book_id = ?", row.MedicineID, row.BookID).First(&med).Error; err == nil {
        out.MedicineName, out.Unit = med.Name, med.Unit
    }
    return out
}

// handlePreviewDoseFix POST /books/:bookId/plans/:id/dose-fix/preview
// 只读预演：把弹窗要的数字一次算清（条数、差额、库存前后、欠账），前端不许自估。
// 读接口也要格：看计划要 plan:view（路由已管），看库存数字另要 medicine:view。
func handlePreviewDoseFix(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        id, ok := parseUintParam(c, "id")
        if !ok {
            return
        }
        var plan Plan
        if err := db.Where("id = ? AND book_id = ?", id, contextBookID(c)).First(&plan).Error; err != nil {
            response.ErrorNotFound(c, "计划不存在")
            return
        }
        var in struct {
            DoseAmount float64 `json:"dose_amount"`
            DoseUnit   string  `json:"dose_unit"`
            MedicineID uint    `json:"medicine_id"`
            Version    uint    `json:"version"`
            Scope      string  `json:"scope"`
            DateFrom   string  `json:"date_from"`
            DateTo     string  `json:"date_to"`
        }
        if err := c.ShouldBindJSON(&in); err != nil {
            response.ErrorBadRequest(c, "参数无效")
            return
        }
        if in.DoseAmount <= 0 {
            response.ErrorBadRequest(c, "剂量必须大于 0")
            return
        }
        member := contextBookMember(c)
        if !memberHasPermission(member, PermMedicineView) {
            response.ErrorForbidden(c, "更正历史出库要动库存，需要「药品与库存 · 查看」权限")
            return
        }
        unit := strings.TrimSpace(in.DoseUnit)
        if unit == "" {
            unit = plan.DoseUnit
        }
        out, err := buildDoseFixPreview(db, plan, in.DoseAmount, unit, in.Scope, in.DateFrom, in.DateTo,
            memberHasPermission(member, PermMedicineEdit), in.MedicineID)
        if err != nil {
            writeError(c, err)
            return
        }
        response.Success(c, out)
    }
}

// handleListDoseFixes GET /books/:bookId/dose-fixes?plan_id=
func handleListDoseFixes(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        if !memberHasPermission(contextBookMember(c), PermMedicineView) {
            // 列表里带库存数字，没有「药品 · 查看」就看不到（复审 M1）。
            response.ErrorForbidden(c, "更正记录里含库存数字，需要「药品与库存 · 查看」权限")
            return
        }
        q := db.Where("book_id = ?", contextBookID(c))
        if v := strings.TrimSpace(c.Query("plan_id")); v != "" {
            q = q.Where("plan_id = ?", utils.Atoi(v, 0))
        }
        var rows []PlanDoseCorrection
        if err := q.Order("id DESC").Limit(100).Find(&rows).Error; err != nil {
            response.ErrorInternal(c, "读取更正记录失败")
            return
        }
        out := make([]doseFixDTO, 0, len(rows))
        for _, row := range rows {
            out = append(out, doseFixToDTO(db, row))
        }
        response.Success(c, gin.H{"items": out})
    }
}

// handleUndoDoseFix POST /books/:bookId/dose-fixes/:id/undo 整批撤销一次剂量更正。
func handleUndoDoseFix(db *gorm.DB) gin.HandlerFunc {
    return func(c *gin.Context) {
        id, ok := parseUintParam(c, "id")
        if !ok {
            return
        }
        // 交叉动作要两格：撤销同样会改历史出库与库存，另要「药品与库存 · 修改」。
        if !memberHasPermission(contextBookMember(c), PermMedicineEdit) {
            response.ErrorForbidden(c, "撤销剂量更正会改回历史出库与库存，需要「药品与库存 · 修改」权限")
            return
        }
        var body struct {
            PlanVersion uint `json:"plan_version"`
        }
        _ = c.ShouldBindJSON(&body)
        var corr PlanDoseCorrection
        err := db.Transaction(func(tx *gorm.DB) error {
            if err := tx.Where("id = ? AND book_id = ?", id, contextBookID(c)).First(&corr).Error; err != nil {
                return ErrNotFound
            }
            if corr.Status != DoseFixApplied {
                return ErrInvalidTransition
            }
            return undoDoseFix(tx, &corr, body.PlanVersion)
        })
        if err != nil {
            writeError(c, err)
            return
        }
        audit.Log(db, c, "medcare_dose_fix_undo", "plan_dose_correction", corr.ID, fmt.Sprintf("%d 条", corr.EventCount))
        publishEventChanged(corr.BookID, "plan", "dose_fix_revert", corr.PlanID, "")
        response.Success(c, gin.H{"correction": doseFixToDTO(db, corr)})
    }
}

// doseFixRequest 是服务端重算后的更正决定。
// Apply=false 时照常保存计划（只改未来），Warn 给前端一句解释——
// 历史更正失败不该把「保存计划」这件事一起挡死，用户改剂量这件事必须能做成。
type doseFixRequest struct {
    Apply    bool
    Scope    string
    DateFrom string
    DateTo   string
    Warn     string
    // UseRange：客户端把 preview 返回的 date_from/date_to 原样回传时为真。
    // 更正必须按用户「看过并确认过」的那段区间执行，不能按保存后的新疗程重算 ——
    // 同一次保存里既改剂量又把起始日往前挪，会让实际更正范围静默扩大（复审 M3）。
    UseRange bool
}

// resolveDoseFixRequest 把前端的「要更正哪个时间段」翻译成可信决定：
// 数字、条数、权限全部服务端重算，客户端只表达意图（AI 是字面执行者，不能信它传来的数量）。
func resolveDoseFixRequest(db *gorm.DB, c *gin.Context, plan Plan, in *doseCorrectionInput, oldAmount float64, oldUnit string, oldMedicineID uint) doseFixRequest {
    var out doseFixRequest
    if in == nil || !strings.EqualFold(strings.TrimSpace(in.Action), "correct") {
        return out // 缺省 = 只改未来，与今天行为逐字节一致
    }
    out.Scope = strings.TrimSpace(in.Scope)
    if out.Scope == "" {
        out.Scope = DoseFixScopePlan
    }
    if out.Scope != DoseFixScopePlan && out.Scope != DoseFixScopeLast90 && out.Scope != DoseFixScopeLast30 && out.Scope != DoseFixScopeCustom {
        out.Warn = "更正范围无效，已只改未来"
        return out
    }
    out.DateFrom = strings.TrimSpace(in.DateFrom)
    out.DateTo = strings.TrimSpace(in.DateTo)
    if isLocalDate(out.DateFrom) && (out.DateTo == "" || isLocalDate(out.DateTo)) {
        out.UseRange = true
    }
    if out.Scope == DoseFixScopeCustom {
        if !isLocalDate(out.DateFrom) {
            out.Warn = "更正起始日期无效，已只改未来"
            return out
        }
        if out.DateTo != "" && !isLocalDate(out.DateTo) {
            out.Warn = "更正结束日期无效，已只改未来"
            return out
        }
    }
    // 换绑药品：历史事件挂的是旧药，跨药更正会把两个药的账搅在一起，直接不更正。
    if oldMedicineID != plan.MedicineID {
        return out
    }
    // 单位变化不做换算：没有可靠换算依据，只能人工盘点。
    if oldUnit != "" && plan.DoseUnit != "" && oldUnit != plan.DoseUnit {
        out.Warn = "剂量单位变了，系统不自动换算历史出库，请到药品库存手工盘点"
        return out
    }
    if math.Abs(plan.DoseAmount-oldAmount) <= doseFixEpsilon {
        return out // 数量没变，无需更正
    }
    if !memberHasPermission(contextBookMember(c), PermMedicineEdit) {
        out.Warn = "更正历史出库会改动药品库存，需要「药品与库存 · 修改」权限，本次已只改未来"
        return out
    }
    if !doseFixPromptEnabled(db) {
        return out
    }
    out.Apply = true
    return out
}


