package medcare

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"smallgo/server/audit"
	"smallgo/server/response"
)

// batchDisabledInput 是「批量启用 / 停用药品」的入参。
type batchDisabledInput struct {
	IDs      []uint `json:"ids"`
	Disabled bool   `json:"disabled"`
}

// handleBatchSetMedicinesDisabled 批量停用 / 启用药品。
// 与单条 disable/enable 同义：停用只关提醒（库存预警、无计划提醒），数据与历史原样保留；
// 已经是目标状态的条目自动跳过，重复调用幂等。
func handleBatchSetMedicinesDisabled(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in batchDisabledInput
		if err := c.ShouldBindJSON(&in); err != nil {
			response.ErrorBadRequest(c, "参数不合法")
			return
		}
		if len(in.IDs) == 0 {
			response.ErrorBadRequest(c, "没有选中药品")
			return
		}
		// 单次上限防止误传超大数组把服务端打满。
		if len(in.IDs) > 200 {
			response.ErrorBadRequest(c, "一次最多操作 200 种药品")
			return
		}
		bookID := contextBookID(c)
		actorID := currentUserID(c)
		var meds []Medicine
		if err := db.Where("id IN ? AND book_id = ?", in.IDs, bookID).Find(&meds).Error; err != nil {
			response.ErrorInternal(c, "查询药品失败")
			return
		}
		if len(meds) == 0 {
			response.ErrorNotFound(c, "药品不存在")
			return
		}
		now := nowUTC()
		changed := 0
		// 记下实际发生状态变化的药品：range 的是副本，事务里改的不会回写 meds，
		// 审计只能按 changedMeds 逐条记，不能拿入参状态判断。
		changedMeds := make([]Medicine, 0, len(meds))
		if err := db.Transaction(func(tx *gorm.DB) error {
			for i := range meds {
				m := &meds[i]
				if m.Disabled == in.Disabled {
					continue
				}
				m.Disabled = in.Disabled
				m.Version++
				m.UpdatedBy = actorID
				m.UpdatedAt = now
				if err := tx.Save(m).Error; err != nil {
					return err
				}
				changed++
				changedMeds = append(changedMeds, *m)
			}
			return nil
		}); err != nil {
			response.ErrorInternal(c, "批量更新药品状态失败")
			return
		}
		// 审计逐条记，和单条停用同 action，方便后台按药检索。
		action, word := "medcare_medicine_enable", "（启用）"
		if in.Disabled {
			action, word = "medcare_medicine_disable", "（停用）"
		}
		for _, m := range changedMeds {
			audit.Log(db, c, action, "medicine", m.ID, m.Name+word)
		}
		response.Success(c, gin.H{"changed": changed})
	}
}
