package medcare

import (
	"smallgo/server/logger"

	"gorm.io/gorm"
)

// medicineSupply 是按未来一周计划估算的用量快照。
type medicineSupply struct {
	DailyUse    float64
	SevenDayUse float64
	DaysLeft    *float64
}

// medicineSupplyStats 批量估算一页药品的可用天数。
// 只计算进行中的计划，暂停/已结束/未来一周无消耗的计划都不产生用量。
func medicineSupplyStats(db *gorm.DB, bookID uint, meds []Medicine, today string) (map[uint]medicineSupply, error) {
	result := make(map[uint]medicineSupply, len(meds))
	if len(meds) == 0 {
		return result, nil
	}
	ids := make([]uint, 0, len(meds))
	for _, medicine := range meds {
		ids = append(ids, medicine.ID)
	}
	var plans []Plan
	if err := db.Where("book_id = ? AND medicine_id IN ? AND status = ?", bookID, ids, PlanActive).Find(&plans).Error; err != nil {
		return nil, err
	}
	usage := make(map[uint]float64, len(meds))
	toDate := addDays(today, 6)
	for _, plan := range plans {
		if plan.DoseAmount <= 0 {
			continue
		}
		times, err := expandPlan(plan, today, toDate)
		if err != nil {
			logger.Warn("medcare: 估算药品未来七天用量失败 plan=%d err=%v", plan.ID, err)
			continue
		}
		usage[plan.MedicineID] += float64(len(times)) * plan.DoseAmount
	}
	for _, medicine := range meds {
		sevenDayUse := usage[medicine.ID]
		supply := medicineSupply{SevenDayUse: sevenDayUse}
		if sevenDayUse > 0 {
			supply.DailyUse = sevenDayUse / 7
			days := medicine.StockQuantity / supply.DailyUse
			if days < 0 {
				days = 0
			}
			supply.DaysLeft = &days
		}
		result[medicine.ID] = supply
	}
	return result, nil
}
