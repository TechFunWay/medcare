package medcare

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"smallgo/server/audit"
	"smallgo/server/response"
)

// handleSetMedicineDisabled 启用 / 停用药品。停用后不提示库存（库存预警、低库存消息），
// 也不提示用药计划（一周无计划提醒）；药品数据、批次、流水与计划都原样保留，可随时重新启用。
func handleSetMedicineDisabled(db *gorm.DB, disabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseUintParam(c, "id")
		if !ok {
			return
		}
		var m Medicine
		if err := db.Where("id = ? AND book_id = ?", id, contextBookID(c)).First(&m).Error; err != nil {
			response.ErrorNotFound(c, "药品不存在")
			return
		}
		if m.Disabled == disabled {
			book, _ := getBook(db, m.BookID)
			response.Success(c, medicineToDTO(db, m, todayIn(book.Timezone)))
			return
		}
		m.Disabled = disabled
		m.Version++
		m.UpdatedBy = currentUserID(c)
		m.UpdatedAt = nowUTC()
		if err := db.Save(&m).Error; err != nil {
			response.ErrorInternal(c, "更新药品状态失败")
			return
		}
		if disabled {
			audit.Log(db, c, "medcare_medicine_disable", "medicine", m.ID, m.Name+"（停用）")
		} else {
			audit.Log(db, c, "medcare_medicine_enable", "medicine", m.ID, m.Name+"（启用）")
		}
		book, _ := getBook(db, m.BookID)
		response.Success(c, medicineToDTO(db, m, todayIn(book.Timezone)))
	}
}
