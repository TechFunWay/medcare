package medcare

import (
    "path/filepath"
    "strings"
    "testing"
    "time"

    "smallgo/server/database"
    "smallgo/server/sysconfig"

    "gorm.io/driver/sqlite"
    "gorm.io/gorm"
    gormlogger "gorm.io/gorm/logger"
)

// doseFixFixture 造一个最小可跑的场景：一个用药本、一个药品、一个批次、
// 一条计划与若干「已完成」事件（每条已按旧剂量出库），外加一条更晚的入库流水（测余量链平移）。
type doseFixFixture struct {
    db       *gorm.DB
    bookID   uint
    medID    uint
    batchID  uint
    planID   uint
    eventIDs []uint
    inID     uint
}

func newDoseFixFixture(t *testing.T, oldDose, batchQty float64, dates []string) *doseFixFixture {
    t.Helper()
    db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "dosefix.db")), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
    if err != nil {
        t.Fatal(err)
    }
    if err := db.AutoMigrate(&MedicationBook{}, &Medicine{}, &MedicineBatch{}, &StockMovement{}, &StockAllocation{}, &Plan{}, &PlanAdjustment{}, &DoseEvent{}, &PlanDoseCorrection{}, &PlanDoseCorrectionItem{}, &database.SystemConfig{}); err != nil {
        t.Fatal(err)
    }
    bookID, medID, batchID, planID := uint(1), uint(11), uint(21), uint(31)
    start := time.Now().AddDate(0, -2, 0)
    db.Create(&MedicationBook{ID: bookID, Name: "妈妈降压药", OwnerUserID: 7, Timezone: BeijingTimezone, Status: BookActive})
    db.Create(&Medicine{ID: medID, BookID: bookID, Name: "环孢素软胶囊", Category: CatOral, Unit: "粒", StockQuantity: batchQty, CreatedBy: 7})
    db.Create(&MedicineBatch{ID: batchID, BookID: bookID, MedicineID: medID, BatchNo: "H20260912", QuantityInitial: batchQty, QuantityRemaining: batchQty, ExpiryDate: "2028-08-31", ReceivedAt: start, CreatedBy: 7})
    db.Create(&Plan{ID: planID, BookID: bookID, MedicineID: medID, Title: "环孢素", Type: CatOral, DoseAmount: oldDose, DoseUnit: "粒", FrequencyType: FreqDaily, Times: `["08:00"]`, StartDate: dates[0], Timezone: BeijingTimezone, Status: PlanActive, CreatedBy: 7})
    var ids []uint
    for i, d := range dates {
        ev := DoseEvent{BookID: bookID, PlanID: planID, MedicineID: medID, MedicineName: "环孢素软胶囊", Type: CatOral, DoseAmount: oldDose, DoseUnit: "粒", ScheduledAt: start.AddDate(0, 0, i), LocalDate: d, LocalTime: "08:00", Status: EventDone, CompletedAt: &start}
        if err := db.Create(&ev).Error; err != nil {
            t.Fatal(err)
        }
        mv := StockMovement{BookID: bookID, MedicineID: medID, Type: "out", QuantityDelta: -oldDose, QuantityAfter: batchQty - oldDose*float64(i+1), EventID: &ev.ID, Reason: "用药完成", EntrySource: StockEntryCompletion, ActorUserID: 7, CreatedAt: start.AddDate(0, 0, i)}
        if err := db.Create(&mv).Error; err != nil {
            t.Fatal(err)
        }
        if err := db.Create(&StockAllocation{BookID: bookID, EventID: ev.ID, BatchID: batchID, Quantity: oldDose, MovementID: mv.ID}).Error; err != nil {
            t.Fatal(err)
        }
        ids = append(ids, ev.ID)
    }
    in := StockMovement{BookID: bookID, MedicineID: medID, BatchID: &batchID, Type: "in", QuantityDelta: 0, QuantityAfter: batchQty, Reason: "入库", EntrySource: StockEntryManual, ActorUserID: 7, CreatedAt: start.AddDate(0, 0, 90)}
    db.Create(&in)
    return &doseFixFixture{db: db, bookID: bookID, medID: medID, batchID: batchID, planID: planID, eventIDs: ids, inID: in.ID}
}

func (f *doseFixFixture) plan(t *testing.T, newDose float64, newUnit string) Plan {
    t.Helper()
    var p Plan
    if err := f.db.Where("id = ?", f.planID).First(&p).Error; err != nil {
        t.Fatal(err)
    }
    p.DoseAmount, p.DoseUnit = newDose, newUnit
    return p
}

func (f *doseFixFixture) stock(t *testing.T) float64 {
    t.Helper()
    var m Medicine
    if err := f.db.Where("id = ?", f.medID).First(&m).Error; err != nil {
        t.Fatal(err)
    }
    return m.StockQuantity
}

func (f *doseFixFixture) batchRemaining(t *testing.T, id uint) float64 {
    t.Helper()
    var b MedicineBatch
    if err := f.db.Where("id = ?", id).First(&b).Error; err != nil {
        return -99999
    }
    return b.QuantityRemaining
}

func (f *doseFixFixture) movement(t *testing.T, eventID uint) StockMovement {
    t.Helper()
    var mv StockMovement
    if err := f.db.Where("event_id = ? AND type = ?", eventID, "out").First(&mv).Error; err != nil {
        t.Fatalf("取事件 %d 的出库流水：%v", eventID, err)
    }
    return mv
}

func (f *doseFixFixture) allocationTotal(t *testing.T, eventID uint) float64 {
    t.Helper()
    var total float64
    f.db.Model(&StockAllocation{}).Where("event_id = ? AND reversed_at IS NULL", eventID).Select("COALESCE(SUM(quantity),0)").Scan(&total)
    return total
}

func doseFixDates(offsets ...int) []string {
    out := make([]string, 0, len(offsets))
    for _, o := range offsets {
        out = append(out, time.Now().AddDate(0, 0, -o).Format("2006-01-02"))
    }
    return out
}

// preview 必须给出条数、差额与库存前后；漏服与当时没扣库存的记录要单独说明。
func TestBuildDoseFixPreview(t *testing.T) {
    old := 1.0
    dates := doseFixDates(20, 19, 18)
    f := newDoseFixFixture(t, old, 218, dates)
    f.db.Create(&DoseEvent{BookID: f.bookID, PlanID: f.planID, MedicineID: f.medID, MedicineName: "环孢素软胶囊", Type: CatOral, DoseAmount: old, DoseUnit: "粒", ScheduledAt: time.Now().AddDate(0, 0, -17), LocalDate: dates[0], LocalTime: "20:00", Status: EventMissed})
    f.db.Create(&DoseEvent{BookID: f.bookID, PlanID: f.planID, MedicineID: f.medID, MedicineName: "环孢素软胶囊", Type: CatOral, DoseAmount: old, DoseUnit: "粒", ScheduledAt: time.Now().AddDate(0, 0, -17).Add(6 * time.Hour), LocalDate: dates[0], LocalTime: "21:00", Status: EventSkipped})
    f.db.Create(&DoseEvent{BookID: f.bookID, PlanID: f.planID, MedicineID: f.medID, MedicineName: "环孢素软胶囊", Type: CatOral, DoseAmount: old, DoseUnit: "粒", ScheduledAt: time.Now(), LocalDate: dates[0], LocalTime: "23:00", Status: EventPending})
    noDeduct := DoseEvent{BookID: f.bookID, PlanID: f.planID, MedicineID: f.medID, MedicineName: "环孢素软胶囊", Type: CatOral, DoseAmount: old, DoseUnit: "粒", ScheduledAt: time.Now().AddDate(0, 0, -16), LocalDate: dates[0], LocalTime: "22:00", Status: EventDone}
    f.db.Create(&noDeduct)

    out, err := buildDoseFixPreview(f.db, f.plan(t, 1, "粒"), 2, "粒", DoseFixScopePlan, "", "", true, 0)
    if err != nil {
        t.Fatal(err)
    }
    if !out.PromptRequired {
        t.Fatalf("剂量变化且有历史记录时应提示，reason=%s", out.Reason)
    }
    if out.EventCount != 3 {
        t.Fatalf("应只有 3 条已完成参与更正，实际 %d", out.EventCount)
    }
    if out.SkippedNoMovement != 1 {
        t.Fatalf("应统计 1 条未扣库存，实际 %d", out.SkippedNoMovement)
    }
    if out.DeltaTotal != 3 {
        t.Fatalf("合计应补扣 3 粒，实际 %v", out.DeltaTotal)
    }
    if out.StockBefore != 218 || out.StockAfter != 215 {
        t.Fatalf("库存应 218 → 215，实际 %v → %v", out.StockBefore, out.StockAfter)
    }
    if out.Debt != 0 {
        t.Fatalf("批次够用不应有欠账，实际 %v", out.Debt)
    }
    // 弹窗要能解释「为什么不是全部记录都被改」与「补扣从哪批先出」，这些数字只能服务端给（R2）。
    if out.SkippedMissed != 1 || out.SkippedSkipped != 1 {
        t.Fatalf("应各统计 1 条漏服与跳过，实际 %d / %d", out.SkippedMissed, out.SkippedSkipped)
    }
    if out.PendingCount < 1 {
        t.Fatalf("今天的待用药也应报条数，实际 %d", out.PendingCount)
    }
    if len(out.Batches) != 1 || out.Batches[0].BatchNo != "H20260912" || out.Batches[0].Remaining != 218 {
        t.Fatalf("应给出 FEFO 首个可用批次，实际 %+v", out.Batches)
    }
    same, _ := buildDoseFixPreview(f.db, f.plan(t, 1, "粒"), 1, "粒", DoseFixScopePlan, "", "", true, 0)
    if same.PromptRequired || same.Reason != "dose_unchanged" {
        t.Fatalf("剂量未变应 reason=dose_unchanged，实际 %+v", same)
    }
    unit, _ := buildDoseFixPreview(f.db, f.plan(t, 1, "粒"), 1, "片", DoseFixScopePlan, "", "", true, 0)
    if unit.PromptRequired || unit.Reason != "unit_changed" {
        t.Fatalf("单位变化应 reason=unit_changed，实际 %+v", unit)
    }
    noperm, _ := buildDoseFixPreview(f.db, f.plan(t, 1, "粒"), 2, "粒", DoseFixScopePlan, "", "", false, 0)
    if noperm.PromptRequired || noperm.Reason != "permission" {
        t.Fatalf("缺权限应 reason=permission，实际 %+v", noperm)
    }
    // 这次保存还把计划换绑到另一个药：历史挂在旧药上，不能跨药更正
    swapped, _ := buildDoseFixPreview(f.db, f.plan(t, 1, "粒"), 2, "粒", DoseFixScopePlan, "", "", true, 99)
    if swapped.PromptRequired || swapped.Reason != "medicine_changed" {
        t.Fatalf("换绑药品应 reason=medicine_changed，实际 %+v", swapped)
    }
}

// 1 → 2：事件数量、原出库流水、批次余量、总库存、更晚流水的余量链都要一起对。
func TestApplyDoseFixIncrease(t *testing.T) {
    dates := doseFixDates(20, 19, 18)
    f := newDoseFixFixture(t, 1, 218, dates)
    err := f.db.Transaction(func(tx *gorm.DB) error {
        _, e := applyDoseFix(tx, f.plan(t, 2, "粒"), 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        return e
    })
    if err != nil {
        t.Fatal(err)
    }
    if got := f.stock(t); got != 215 {
        t.Fatalf("库存应 218 → 215，实际 %v", got)
    }
    if got := f.batchRemaining(t, f.batchID); got != 215 {
        t.Fatalf("批次余量应同步降到 215，实际 %v", got)
    }
    for _, id := range f.eventIDs {
        mv := f.movement(t, id)
        if mv.QuantityDelta != -2 {
            t.Fatalf("事件 %d 的原出库流水应就地改成 -2，实际 %v", id, mv.QuantityDelta)
        }
        if mv.CorrectedAt == nil {
            t.Fatalf("事件 %d 的流水应打「已更正」标", id)
        }
        var mvCount int64
        f.db.Model(&StockMovement{}).Where("event_id = ?", id).Count(&mvCount)
        if mvCount != 1 {
            t.Fatalf("一个事件在明细里必须只有一条流水，实际 %d 条", mvCount)
        }
        if got := f.allocationTotal(t, id); got != 2 {
            t.Fatalf("事件 %d 的批次分摊应为 2，实际 %v", id, got)
        }
        var ev DoseEvent
        f.db.Where("id = ?", id).First(&ev)
        if ev.DoseAmount != 2 || ev.DoseCorrectedAt == nil {
            t.Fatalf("事件 %d 剂量应改为 2 并打标，实际 %v / %v", id, ev.DoseAmount, ev.DoseCorrectedAt)
        }
    }
    var lastMV StockMovement
    if err := f.db.Where("id = ?", f.inID).First(&lastMV).Error; err != nil {
        t.Fatal(err)
    }
    // 复审 B9：入库行的「余 X」是批次口径，不能被总库存差额平移，否则明细里会出现「余 -24」。
    if lastMV.QuantityAfter != 218 {
        t.Fatalf("入库行的余量不该被平移，实际 %v", lastMV.QuantityAfter)
    }
    var chain []StockMovement
    if err := f.db.Where("book_id = ? AND medicine_id = ? AND type = ?", f.bookID, f.medID, "out").Order("id ASC").Find(&chain).Error; err != nil {
        t.Fatal(err)
    }
    // 每条流水的「变动后余量」是当时的药品总库存快照：三次都改扣 2 粒后应为 216/214/212。
    if len(chain) != 3 || chain[0].QuantityAfter != 216 || chain[1].QuantityAfter != 214 || chain[2].QuantityAfter != 212 {
        t.Fatalf("出库余量链应为 216/214/212，实际 %+v", chain)
    }
    var corr PlanDoseCorrection
    if err := f.db.Where("plan_id = ?", f.planID).First(&corr).Error; err != nil {
        t.Fatal(err)
    }
    if corr.EventCount != 3 || corr.DeltaTotal != 3 || corr.Debt != 0 || corr.StockBefore != 218 || corr.StockAfter != 215 {
        t.Fatalf("更正记录数字不对：%+v", corr)
    }
    if corr.DoseBeforeAmount != 1 || corr.DoseAfterAmount != 2 || corr.DateFrom != dates[0] {
        t.Fatalf("更正记录剂量与区间不对：%+v", corr)
    }
    var adj PlanAdjustment
    if err := f.db.Where("scope = ? AND plan_id = ?", ScopePlanDoseFix, f.planID).First(&adj).Error; err != nil {
        t.Fatalf("应写计划调整记录：%v", err)
    }
}

// 2 → 1：少吃了要退回，退回必须回到原批次，库存回升。
func TestApplyDoseFixDecrease(t *testing.T) {
    f := newDoseFixFixture(t, 2, 200, doseFixDates(20, 19))
    err := f.db.Transaction(func(tx *gorm.DB) error {
        _, e := applyDoseFix(tx, f.plan(t, 1, "粒"), 2, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        return e
    })
    if err != nil {
        t.Fatal(err)
    }
    if got := f.stock(t); got != 202 {
        t.Fatalf("库存应回升到 202，实际 %v", got)
    }
    if got := f.batchRemaining(t, f.batchID); got != 202 {
        t.Fatalf("退回应回到原批次，实际批次余量 %v", got)
    }
    for _, id := range f.eventIDs {
        if mv := f.movement(t, id); mv.QuantityDelta != -1 {
            t.Fatalf("事件 %d 流水应改写为 -1，实际 %v", id, mv.QuantityDelta)
        }
        if got := f.allocationTotal(t, id); got != 1 {
            t.Fatalf("事件 %d 分摊应缩回 1，实际 %v", id, got)
        }
    }
}

// 补扣超过批次余量：允许扣成负数，差额挂「剂量更正欠账」批次，总库存可为负（Q4 定稿）。
func TestApplyDoseFixNegativeStock(t *testing.T) {
    f := newDoseFixFixture(t, 1, 1, doseFixDates(20, 19, 18))
    var corr PlanDoseCorrection
    err := f.db.Transaction(func(tx *gorm.DB) error {
        c, e := applyDoseFix(tx, f.plan(t, 2, "粒"), 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        corr = c
        return e
    })
    if err != nil {
        t.Fatal(err)
    }
    if got := f.stock(t); got != -2 {
        t.Fatalf("库存应扣成 -2（欠 2 粒），实际 %v", got)
    }
    if corr.Debt != 2 {
        t.Fatalf("更正记录应记下欠账 2，实际 %v", corr.Debt)
    }
    var debtBatches []MedicineBatch
    f.db.Where("batch_no = ?", BatchNoDoseDebt).Find(&debtBatches)
    if len(debtBatches) != 1 || debtBatches[0].QuantityRemaining != -2 {
        t.Fatalf("应新建一条欠账批次承载负数，实际 %+v", debtBatches)
    }
    // 下次入库要能自动把欠账抵掉：库存 = 各批次余量之和
    var total float64
    f.db.Model(&MedicineBatch{}).Where("book_id = ? AND medicine_id = ?", f.bookID, f.medID).Select("COALESCE(SUM(quantity_remaining),0)").Scan(&total)
    if total != f.stock(t) {
        t.Fatalf("库存必须等于批次余量之和，否则会被 03:30 对账改回去：%v vs %v", total, f.stock(t))
    }
}

// 幂等：同一剂量重复提交第二次不该再改任何东西。
func TestApplyDoseFixIdempotent(t *testing.T) {
    f := newDoseFixFixture(t, 1, 218, doseFixDates(20, 19))
    run := func() PlanDoseCorrection {
        var corr PlanDoseCorrection
        err := f.db.Transaction(func(tx *gorm.DB) error {
            c, e := applyDoseFix(tx, f.plan(t, 2, "粒"), 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
            corr = c
            return e
        })
        if err != nil {
            t.Fatal(err)
        }
        return corr
    }
    if first := run(); first.EventCount != 2 {
        t.Fatalf("第一次应更正 2 条，实际 %d", first.EventCount)
    }
    if second := run(); second.ID != 0 {
        t.Fatalf("第二次应无事可做，实际生成了更正 %d", second.ID)
    }
    if got := f.stock(t); got != 216 {
        t.Fatalf("重复提交不该二次扣减，库存应停在 216，实际 %v", got)
    }
    var corrCount int64
    f.db.Model(&PlanDoseCorrection{}).Count(&corrCount)
    if corrCount != 1 {
        t.Fatalf("空更正不该留在表里，实际 %d 条", corrCount)
    }
}

// 撤销：一切回到更正前；撤销过的不能再撤销。
func TestUndoDoseFix(t *testing.T) {
    f := newDoseFixFixture(t, 1, 218, doseFixDates(20, 19, 18))
    var corr PlanDoseCorrection
    if err := f.db.Transaction(func(tx *gorm.DB) error {
        c, e := applyDoseFix(tx, f.plan(t, 2, "粒"), 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        corr = c
        return e
    }); err != nil {
        t.Fatal(err)
    }
    if err := f.db.Transaction(func(tx *gorm.DB) error {
        var load PlanDoseCorrection
        if err := tx.Where("id = ?", corr.ID).First(&load).Error; err != nil {
            return err
        }
        return undoDoseFix(tx, &load, 0)
    }); err != nil {
        t.Fatal(err)
    }
    if got := f.stock(t); got != 218 {
        t.Fatalf("撤销后库存应回到 218，实际 %v", got)
    }
    if got := f.batchRemaining(t, f.batchID); got != 218 {
        t.Fatalf("撤销后批次余量应回到 218，实际 %v", got)
    }
    for _, id := range f.eventIDs {
        if mv := f.movement(t, id); mv.QuantityDelta != -1 || mv.CorrectedAt != nil {
            t.Fatalf("事件 %d 的流水应还原，实际 delta=%v corrected_at=%v", id, mv.QuantityDelta, mv.CorrectedAt)
        }
        if got := f.allocationTotal(t, id); got != 1 {
            t.Fatalf("事件 %d 的分摊应还原成 1，实际 %v", id, got)
        }
        var ev DoseEvent
        f.db.Where("id = ?", id).First(&ev)
        if ev.DoseAmount != 1 || ev.DoseCorrectedAt != nil || ev.DoseCorrectionID != nil {
            t.Fatalf("事件 %d 剂量与标记应还原，实际 %+v", id, ev)
        }
    }
    var lastMV StockMovement
    f.db.Where("id = ?", f.inID).First(&lastMV)
    if lastMV.QuantityAfter != 218 {
        t.Fatalf("撤销要把余量链平移回来，实际 %v", lastMV.QuantityAfter)
    }
    var reverted PlanDoseCorrection
    f.db.Where("id = ?", corr.ID).First(&reverted)
    if reverted.Status != DoseFixReverted || reverted.RevertedAt == nil {
        t.Fatalf("更正记录应标记已撤销，实际 %+v", reverted)
    }
    // 再撤销要顶得住
    if err := f.db.Transaction(func(tx *gorm.DB) error {
        var load PlanDoseCorrection
        tx.Where("id = ?", corr.ID).First(&load)
        if load.Status != DoseFixApplied {
            return ErrInvalidTransition
        }
        return undoDoseFix(tx, &load, 0)
    }); err == nil {
        t.Fatal("已撤销的更正不应能被再次撤销")
    }
}

// 更正之后那条记录又被人工改过 → 快照对不上，撤销必须拒绝，不能盲抹。
func TestUndoDoseFixRejectsManualChange(t *testing.T) {
    f := newDoseFixFixture(t, 1, 218, doseFixDates(20, 19))
    var corr PlanDoseCorrection
    f.db.Transaction(func(tx *gorm.DB) error {
        c, e := applyDoseFix(tx, f.plan(t, 2, "粒"), 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        corr = c
        return e
    })
    f.db.Model(&StockMovement{}).Where("event_id = ? AND type = ?", f.eventIDs[0], "out").UpdateColumn("quantity_delta", -5)
    err := f.db.Transaction(func(tx *gorm.DB) error {
        var load PlanDoseCorrection
        if err := tx.Where("id = ?", corr.ID).First(&load).Error; err != nil {
            return err
        }
        return undoDoseFix(tx, &load, 0)
    })
    if err == nil || !strings.Contains(err.Error(), "又被改动过") {
        t.Fatalf("应拒绝撤销并说明原因，实际 %v", err)
    }
}

// 区间解析：计划范围到 min(今天, 计划结束日)；自定义要校验格式与先后。
func TestDoseFixRange(t *testing.T) {
    plan := Plan{StartDate: "2026-01-05", Timezone: BeijingTimezone}
    from, to, err := doseFixRange(plan, DoseFixScopePlan, "", "")
    if err != nil || from != "2026-01-05" || to != todayIn(BeijingTimezone) {
        t.Fatalf("计划范围应为开始日 ~ 今天，实际 %v ~ %v err=%v", from, to, err)
    }
    // 疗程已结束的旧计划：更正区间不能越过计划结束日期（不能凭空补出疗程外的出库）
    ended := Plan{StartDate: "2026-01-05", EndDate: "2026-03-01", Timezone: BeijingTimezone}
    _, to, err = doseFixRange(ended, DoseFixScopePlan, "", "")
    if err != nil || to != "2026-03-01" {
        t.Fatalf("有结束日期时区间应止于疗程，实际 %v err=%v", to, err)
    }
    if _, _, err := doseFixRange(Plan{StartDate: "2026-05-06", EndDate: "2026-05-01", Timezone: BeijingTimezone}, DoseFixScopePlan, "", ""); err == nil {
        t.Fatal("区间为空（开始晚于结束）应报错，不能生成反向更正")
    }
    if _, _, err := doseFixRange(plan, DoseFixScopeCustom, "2026-13-99", ""); err == nil {
        t.Fatal("非法日期应报错")
    }
    if _, _, err := doseFixRange(plan, DoseFixScopeCustom, "2026-05-06", "2026-05-01"); err == nil {
        t.Fatal("起始晚于结束应报错")
    }
    if _, _, err := doseFixRange(plan, "everything", "", ""); err == nil {
        t.Fatal("未知范围应报错")
    }
}

// B1：系统级配置存在 user_id=0。之前传当前用户 id，永远查不到记录 → 走 fail-open 分支，
// 管理员把开关拨到 never 也没用（预览照样提示、后端照样能更正）。
func TestDoseFixNeverSettingTakesEffect(t *testing.T) {
    f := newDoseFixFixture(t, 1, 218, doseFixDates(20, 19))
    if !doseFixPromptEnabled(f.db) {
        t.Fatal("默认应为 ask（要提示）")
    }
    if err := sysconfig.UpdateConfig(f.db, "medcare_dose_change_correction_prompt", "never", 0); err != nil {
        t.Fatal(err)
    }
    if doseFixPromptEnabled(f.db) {
        t.Fatal("配置 never 后仍提示，说明系统键读错了归属")
    }
    out, err := buildDoseFixPreview(f.db, f.plan(t, 1, "粒"), 2, "粒", DoseFixScopePlan, "", "", true, 0)
    if err != nil {
        t.Fatal(err)
    }
    if out.PromptRequired || out.Reason != "config_never" {
        t.Fatalf("never 时预览应返回 config_never，实际 %+v", out)
    }
}

// B2：计划换绑到别的药之后，历史事件仍挂旧药。候选必须按药品过滤，
// 否则会拿新药的批次去补扣、改旧药的流水，两个药的账一起坏掉。
func TestDoseFixCandidatesScopedToMedicine(t *testing.T) {
    dates := doseFixDates(20, 19)
    f := newDoseFixFixture(t, 1, 218, dates)
    f.db.Create(&Medicine{ID: 12, BookID: f.bookID, Name: "别的药", Category: CatOral, Unit: "粒", StockQuantity: 50, CreatedBy: 7})
    f.db.Create(&MedicineBatch{ID: 22, BookID: f.bookID, MedicineID: 12, BatchNo: "B1", QuantityInitial: 50, QuantityRemaining: 50, ExpiryDate: "2029-01-01", ReceivedAt: time.Now().AddDate(0, -1, 0)})
    // 历史 done 事件仍挂 11 号药（换绑不会回写历史），计划现在指向 12 号药
    p := f.plan(t, 2, "粒")
    p.MedicineID = 12
    var corr PlanDoseCorrection
    err := f.db.Transaction(func(tx *gorm.DB) error {
        c, e := applyDoseFix(tx, p, 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        corr = c
        return e
    })
    if err != nil {
        t.Fatal(err)
    }
    if corr.ID != 0 {
        t.Fatalf("跨药历史不该被更正，却生成了更正 %+v", corr)
    }
    for _, id := range f.eventIDs {
        if mv := f.movement(t, id); mv.QuantityDelta != -1 {
            t.Fatalf("旧药流水被改写：%v", mv.QuantityDelta)
        }
    }
    if got := f.batchRemaining(t, 22); got != 50 {
        t.Fatalf("新药批次被误扣，余量 %v", got)
    }
}

// B5：超过单次上限必须给可行动的提示（预览阶段就挡住），不能让用户点了「更正」吃一个 500。
func TestDoseFixOverLimit(t *testing.T) {
    restore := doseFixMaxEvents
    doseFixMaxEvents = 1
    defer func() { doseFixMaxEvents = restore }()
    f := newDoseFixFixture(t, 1, 218, doseFixDates(20, 19, 18))
    out, err := buildDoseFixPreview(f.db, f.plan(t, 1, "粒"), 2, "粒", DoseFixScopePlan, "", "", true, 0)
    if err != nil {
        t.Fatal(err)
    }
    if out.PromptRequired || out.Reason != "too_many" || out.MaxEvents != 1 {
        t.Fatalf("超限应返回 too_many 与上限，实际 %+v", out)
    }
    err = f.db.Transaction(func(tx *gorm.DB) error {
        _, e := applyDoseFix(tx, f.plan(t, 2, "粒"), 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        return e
    })
    if err == nil || !strings.Contains(err.Error(), "缩小时间范围") {
        t.Fatalf("apply 也应挡住超限并说明办法，实际 %v", err)
    }
}

// B4：更正之后用户又「撤销完成」，分摊会被整体冲销。此时按快照硬回滚会凭空造出一条
// 实扣分摊、库存虚增，必须拒绝撤销。
func TestDoseFixUndoAfterCompletionUndone(t *testing.T) {
    f := newDoseFixFixture(t, 1, 218, doseFixDates(20, 19))
    var corr PlanDoseCorrection
    if err := f.db.Transaction(func(tx *gorm.DB) error {
        c, e := applyDoseFix(tx, f.plan(t, 2, "粒"), 1, "粒", doseFixRequest{Apply: true, Scope: DoseFixScopePlan}, 7)
        corr = c
        return e
    }); err != nil {
        t.Fatal(err)
    }
    // 模拟今日页「撤销完成」：分摊冲销、退回批次
    if err := f.db.Transaction(func(tx *gorm.DB) error {
        return restoreAllocations(tx, f.eventIDs[0], f.bookID, 7)
    }); err != nil {
        t.Fatal(err)
    }
    err := f.db.Transaction(func(tx *gorm.DB) error {
        var load PlanDoseCorrection
        if e := tx.Where("id = ?", corr.ID).First(&load).Error; e != nil {
            return e
        }
        return undoDoseFix(tx, &load, 0)
    })
    if err == nil || !strings.Contains(err.Error(), "不能自动撤销") && !strings.Contains(err.Error(), "无法自动撤销") {
        t.Fatalf("应拒绝撤销，实际 %v", err)
    }
}
