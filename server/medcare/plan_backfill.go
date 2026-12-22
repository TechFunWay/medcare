package medcare

import (
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"smallgo/server/audit"
	"smallgo/server/response"
)

// planStockBackfillItem 是一条待补出库的历史用药（计划里已排到、时间已过，但没有对应出库流水）。
type planStockBackfillItem struct {
	EventID    uint    `json:"event_id"`
	LocalDate  string  `json:"local_date"`
	LocalTime  string  `json:"local_time"`
	DoseAmount float64 `json:"dose_amount"`
	DoseUnit   string  `json:"dose_unit"`
}

// planStockBackfillPreview 是「是否补出库记录」弹窗需要的服务端数字（前端不自己估）。
type planStockBackfillPreview struct {
	PlanID    uint                    `json:"plan_id"`
	Count     int                     `json:"count"`
	TotalDose float64                 `json:"total_dose"`
	Items     []planStockBackfillItem `json:"items"`
}

// findPlanStockBackfillCandidates 找出「原计划有安排、但没有任何出库记录」的已到点事件。
// 只认 pending / missed：患者尚未点完成的历史安排。跳过（skipped）不算（当时没用药），
// 已完成（done）不算（是否有扣库存由完成时的选择决定，不能追着人家改）。
// 判断「有没有出库记录」按 event_id 关联的 type=out 的 stock_movements，不能只看状态。
func findPlanStockBackfillCandidates(db *gorm.DB, plan Plan) ([]DoseEvent, error) {
	var events []DoseEvent
	err := db.Where("book_id = ? AND plan_id = ? AND status IN ? AND scheduled_at < ?",
		plan.BookID, plan.ID, []string{EventPending, EventMissed}, nowUTC()).
		Where("NOT EXISTS (SELECT 1 FROM stock_movements WHERE stock_movements.event_id = dose_events.id AND stock_movements.book_id = dose_events.book_id AND stock_movements.type = ?)", "out").
		Order("scheduled_at ASC").Find(&events).Error
	return events, err
}

func buildPlanStockBackfillPreview(db *gorm.DB, plan Plan) planStockBackfillPreview {
	out := planStockBackfillPreview{PlanID: plan.ID, Items: []planStockBackfillItem{}}
	events, err := findPlanStockBackfillCandidates(db, plan)
	if err != nil {
		return out
	}
	out.Count = len(events)
	for _, ev := range events {
		out.TotalDose += ev.DoseAmount
		if len(out.Items) < 50 {
			out.Items = append(out.Items, planStockBackfillItem{
				EventID: ev.ID, LocalDate: ev.LocalDate, LocalTime: ev.LocalTime,
				DoseAmount: ev.DoseAmount, DoseUnit: ev.DoseUnit,
			})
		}
	}
	return out
}

// handlePreviewPlanStockBackfill GET /books/:bookId/plans/:id/backfill-stock/preview
func handlePreviewPlanStockBackfill(db *gorm.DB) gin.HandlerFunc {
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
		response.Success(c, buildPlanStockBackfillPreview(db, plan))
	}
}

type planStockBackfillInput struct {
	EventIDs      []uint `json:"event_ids"`
	AllowShortage bool   `json:"allow_shortage"`
}

// handleBackfillPlanStock POST /books/:bookId/plans/:id/backfill-stock
// 把「已到点但没有出库记录」的历史事件补记为完成并 FEFO 扣库存（复用 completeEventCore）。
func handleBackfillPlanStock(db *gorm.DB) gin.HandlerFunc {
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
		// 补出库会改库存：除路由的「用药计划 · 修改」外，还要「药品与库存 · 修改」这一格。
		if !memberHasPermission(contextBookMember(c), PermMedicineEdit) {
			response.ErrorForbidden(c, "补出库记录会改动药品库存，需要「药品与库存 · 修改」权限")
			return
		}
		var in planStockBackfillInput
		_ = c.ShouldBindJSON(&in)
		cands, err := findPlanStockBackfillCandidates(db, plan)
		if err != nil {
			response.ErrorInternal(c, "读取待补出库记录失败")
			return
		}
		if len(in.EventIDs) > 0 {
			want := make(map[uint]bool, len(in.EventIDs))
			for _, eid := range in.EventIDs {
				want[eid] = true
			}
			filtered := make([]DoseEvent, 0, len(cands))
			for _, ev := range cands {
				if want[ev.ID] {
					filtered = append(filtered, ev)
				}
			}
			cands = filtered
		}
		completed := 0
		failed := 0
		deducted := 0.0
		shortage := 0.0
		failures := make([]gin.H, 0)
		for _, cand := range cands {
			did := false
			var allocQty, shortQty float64
			err := db.Transaction(func(tx *gorm.DB) error {
				var ev DoseEvent
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND book_id = ?", cand.ID, plan.BookID).First(&ev).Error; err != nil {
					return err
				}
				if ev.Status != EventPending && ev.Status != EventMissed {
					return nil
				}
				var exist int64
				tx.Model(&StockMovement{}).Where("book_id = ? AND event_id = ? AND type = ?", plan.BookID, ev.ID, "out").Count(&exist)
				if exist > 0 {
					return nil
				}
				allocs, short, err := completeEventCore(tx, &ev, completeEventInput{AllowShortage: in.AllowShortage}, currentUserID(c))
				if err != nil {
					return err
				}
				allocQty = sumAllocations(allocs)
				shortQty = short
				did = true
				return nil
			})
			if err != nil {
				failed++
				code, message := batchErrorInfo(err)
				failures = append(failures, gin.H{"event_id": cand.ID, "code": code, "message": message})
				continue
			}
			if did {
				completed++
				deducted += allocQty
				shortage += shortQty
			}
		}
		if completed > 0 {
			autoCompletePlan(db, plan.ID)
			publishEventChanged(plan.BookID, "plan", "stock_backfill", plan.ID, "")
			audit.Log(db, c, "medcare_plan_stock_backfill", "plan", plan.ID, fmt.Sprintf("补出库 %d 条", completed))
		}
		response.Success(c, gin.H{"completed": completed, "failed": failed, "deducted": deducted, "shortage": shortage, "failures": failures})
	}
}

// noPlanWeekDays 是「一周都没计划」的判定门槛（天）。
const noPlanWeekDays = 7

// findNoPlanWeekMedicines 找出一周以上没有在用计划、且没有停用的药品（用于提醒，不算库存预警）。
// 口径：非归档、未停用；没有 active/paused 计划；最后一条非归档计划的更新时间（无计划则用建档时间）
// 已超过 7 天。仅更新过档案（如改备注）不重置——只看计划活跃时间。
func findNoPlanWeekMedicines(db *gorm.DB, bookID uint) ([]Medicine, error) {
	var meds []Medicine
	if err := db.Where("book_id = ? AND archived_at IS NULL AND disabled = ?", bookID, false).Find(&meds).Error; err != nil {
		return nil, err
	}
	if len(meds) == 0 {
		return meds, nil
	}
	ids := make([]uint, 0, len(meds))
	for _, m := range meds {
		ids = append(ids, m.ID)
	}
	active, err := activePlanCounts(db, bookID, ids)
	if err != nil {
		return nil, err
	}
	// SQLite 会把 MAX(updated_at) 扫成字符串，直接取 Plan 行在 Go 里比时间（数量小）。
	var lastPlans []Plan
	if err := db.Model(&Plan{}).Select("medicine_id, updated_at").
		Where("book_id = ? AND medicine_id IN ? AND status <> ?", bookID, ids, PlanArchived).
		Find(&lastPlans).Error; err != nil {
		return nil, err
	}
	lastBy := make(map[uint]time.Time, len(lastPlans))
	for _, p := range lastPlans {
		if p.UpdatedAt.After(lastBy[p.MedicineID]) {
			lastBy[p.MedicineID] = p.UpdatedAt
		}
	}
	cutoff := nowUTC().AddDate(0, 0, -noPlanWeekDays)
	out := make([]Medicine, 0, len(meds))
	for _, m := range meds {
		if active[m.ID] > 0 {
			continue
		}
		t := m.CreatedAt
		if lt, ok := lastBy[m.ID]; ok && lt.After(t) {
			t = lt
		}
		if t.Before(cutoff) {
			out = append(out, m)
		}
	}
	return out, nil
}
