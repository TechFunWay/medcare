package medcare

import (
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"smallgo/server/audit"
	"smallgo/server/response"
)

// completeEventInput 是「完成一条用药」的入参，单条打卡与批量补记共用同一套语义。
type completeEventInput struct {
	Version       uint   `json:"version"`
	DeductStock   *bool  `json:"deduct_stock"`
	AllowShortage bool   `json:"allow_shortage"`
	Note          string `json:"note"`
}

// completeEventCore 在事务内把一条用药事件标记为已完成：扣库存 + 改状态 + 取消该事件的通知任务。
// 单条打卡与批量补记都走这里，保证两条路径的库存与状态口径完全一致。
// 已经是完成状态的事件按幂等处理，直接返回成功；已跳过的（医生/自己调整）不允许再补记。
func completeEventCore(tx *gorm.DB, ev *DoseEvent, in completeEventInput, actorID uint) ([]StockAllocation, float64, error) {
	if ev.Status == EventDone {
		return nil, 0, nil
	}
	if ev.Status == EventSkipped {
		return nil, 0, ErrInvalidTransition
	}
	if in.Version > 0 && in.Version != ev.Version {
		return nil, 0, ErrVersionConflict
	}
	wasMissed := ev.Status == EventMissed || ev.WasMissed
	deduct := true
	if in.DeductStock != nil {
		deduct = *in.DeductStock
	}
	var allocations []StockAllocation
	var shortage float64
	if deduct {
		book, _ := getBook(tx, ev.BookID)
		var err error
		allocations, shortage, err = deductFEFO(tx, ev.BookID, ev.MedicineID, ev.DoseAmount, ev.ID, todayIn(book.Timezone), actorID)
		if err != nil {
			return nil, 0, err
		}
		if shortage > 0 && !in.AllowShortage {
			return nil, 0, ErrStockShortage
		}
	}
	now := nowUTC()
	ev.Status = EventDone
	ev.CompletedAt = &now
	ev.CompletedBy = uintPtr(actorID)
	if ev.Type == "infusion" {
		ev.ActualEndAt = &now
	}
	// 打卡不带备注时保留已有备注（可能先经 /note 接口写过），
	// 不要无条件覆盖成空串。
	if in.Note != "" {
		ev.Note = in.Note
	}
	ev.WasMissed = wasMissed
	ev.StockShortage = shortage > 0
	ev.Version++
	ev.UpdatedAt = now
	if err := tx.Save(&ev).Error; err != nil {
		return nil, 0, err
	}
	cancelEventJobs(tx, ev.ID)
	return allocations, shortage, nil
}

// batchCompleteInput 是「一次补记多条用药」的入参。
// IDs 为要补记的事件；每条独立事务，个别失败（库存不足等）不影响其它条目。
type batchCompleteInput struct {
	IDs           []uint `json:"ids"`
	DeductStock   *bool  `json:"deduct_stock"`
	AllowShortage bool   `json:"allow_shortage"`
	Note          string `json:"note"`
}

// batchCompleteResult 汇总一次批量补记的结果：成功多少、失败多少、失败原因是什么。
type batchCompleteResult struct {
	Completed int                 `json:"completed"`
	Failed    int                 `json:"failed"`
	Results   []BatchCompleteItem `json:"results"`
}

// BatchCompleteItem 是批量补记里单条的结果，便于前端逐条提示哪条没成功、为什么。
type BatchCompleteItem struct {
	ID      uint   `json:"id"`
	OK      bool   `json:"ok"`
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// handleBatchCompleteEvents 一次补记多条用药。
// 过去某天忘了点「完成」、事后想一次性补上的场景用这个：一条一条点不仅慢，
// 每点一次都要重新拉整页数据，页面还跳回顶部。这里把逐条处理放在服务端一次做完，
// 前端只刷新一次。
func handleBatchCompleteEvents(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !requireCanRecord(c) {
			response.ErrorForbidden(c, "管理员没有把「用药记录 · 点完成」的权限给你，补记请找管理员在「成员与权限」里开通")
			return
		}
		var in batchCompleteInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数不合法")
			return
		}
		if len(in.IDs) == 0 {
			response.ErrorBadRequest(c, "没有要补记的用药")
			return
		}
		// 单次上限防止误传超大数组把服务端打满。
		if len(in.IDs) > 200 {
			response.ErrorBadRequest(c, "一次最多补记 200 条")
			return
		}
		bookID := contextBookID(c)
		actorID := currentUserID(c)
		result := batchCompleteResult{Results: make([]BatchCompleteItem, 0, len(in.IDs))}
		for _, id := range in.IDs {
			item := BatchCompleteItem{ID: id}
			var ev DoseEvent
			err := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND book_id = ?", id, bookID).First(&ev).Error; err != nil {
					return err
				}
				_, _, err := completeEventCore(tx, &ev, completeEventInput{
					DeductStock:   in.DeductStock,
					AllowShortage: in.AllowShortage,
					Note:          in.Note,
				}, actorID)
				return err
			})
			if err != nil {
				item.OK = false
				item.Code, item.Message = batchErrorInfo(err)
				result.Failed++
				result.Results = append(result.Results, item)
				continue
			}
			item.OK = true
			result.Completed++
			result.Results = append(result.Results, item)
			autoCompletePlan(db, ev.PlanID)
			publishEventChanged(ev.BookID, "event", "completed", ev.ID, "")
		}
		// 一次请求记一条操作日志：详情里带上成功与失败条数，避免刷屏。
		audit.Log(db, c, "medcare_event_batch_complete", "dose_event", 0,
			strings.TrimSpace("批量补记用药：成功 "+strconv.Itoa(result.Completed)+" 条，失败 "+strconv.Itoa(result.Failed)+" 条"))
		response.Success(c, result)
	}
}

// batchErrorInfo 把内部错误翻译成与单条接口一致的业务码与文案，
// 前端可以复用「库存不足 → 仍要补记」的确认逻辑。
func batchErrorInfo(err error) (int, string) {
	switch {
	case errors.Is(err, ErrStockShortage):
		return 2002, "库存不足"
	case errors.Is(err, ErrStockExpired):
		return 2003, "仅剩过期批次"
	case errors.Is(err, ErrInvalidTransition):
		return 2004, "当前状态不允许此操作"
	case errors.Is(err, ErrVersionConflict):
		return 2007, "数据已被其他成员更新，请刷新后重试"
	case errors.Is(err, ErrNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		return 404, "记录不存在"
	default:
		return 500, "操作失败，请稍后重试"
	}
}
