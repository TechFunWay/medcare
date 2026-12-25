package medcare

import (
	"smallgo/server/logger"

	"gorm.io/gorm"
)

// medicineSupply 是按「频率定义」估算的用量快照：日均消耗、按日均折算的 7 天用量与够用天数。
type medicineSupply struct {
	DailyUse    float64
	SevenDayUse float64
	DaysLeft    *float64
}

// planDailyUse 按频率定义算这个计划的日均消耗（稳态口径），与「未来窗口还剩几次」无关：
// 明天才开始、每天两次的计划就是每天 2 次，不会被 7 天窗口摊薄成 1.71。
// 已完成的计划由调用方按 status 过滤；进行中的定义已过期（end_date < today）不计用量。
// ok=false 表示这种频率（指定日期等）算不出静态日均，调用方改用未来 7 天展开平均。
func planDailyUse(plan Plan, today string) (daily float64, ok bool) {
	if plan.DoseAmount <= 0 {
		return 0, true
	}
	if plan.EndDate != "" && plan.EndDate < today {
		return 0, true
	}
	n := len(frequencyTimes(plan))
	switch plan.FrequencyType {
	case FreqDaily:
		if n == 0 {
			n = 1
		}
		return float64(n) * plan.DoseAmount, true
	case FreqEveryNDays:
		if n == 0 {
			n = 1
		}
		d := plan.IntervalDays
		if d < 1 {
			d = 1
		}
		return float64(n) * plan.DoseAmount / float64(d), true
	case FreqWeekly:
		w := len(frequencyWeekdays(plan))
		if w == 0 {
			return 0, true
		}
		if n == 0 {
			n = 1
		}
		return float64(w) * float64(n) * plan.DoseAmount / 7, true
	case FreqIntervalHours:
		if plan.IntervalHours <= 0 {
			return 0, true
		}
		return 24.0 / float64(plan.IntervalHours) * plan.DoseAmount, true
	default:
		return 0, false
	}
}

// medicineSupplyStats 批量估算一页药品的可用天数。
// 只算进行中（status=active）的计划；完成、暂停、已过期都不产生用量（2026-12-24 用户定口径）。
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
	sumDaily := make(map[uint]float64, len(meds))
	sumWindow := make(map[uint]float64, len(meds))
	toDate := addDays(today, 6)
	for _, plan := range plans {
		if plan.DoseAmount <= 0 {
			continue
		}
		if daily, ok := planDailyUse(plan, today); ok {
			sumDaily[plan.MedicineID] += daily
			continue
		}
		// 指定日期这类动态频率：按未来 7 天实际展开的次数摊成日均。
		times, err := expandPlan(plan, today, toDate)
		if err != nil {
			logger.Warn("medcare: 估算药品未来七天用量失败 plan=%d err=%v", plan.ID, err)
			continue
		}
		sumWindow[plan.MedicineID] += float64(len(times)) * plan.DoseAmount
	}
	for _, medicine := range meds {
		daily := sumDaily[medicine.ID] + sumWindow[medicine.ID]/7
		if daily <= 0 {
			continue
		}
		supply := medicineSupply{DailyUse: daily, SevenDayUse: daily * 7}
		days := medicine.StockQuantity / daily
		if days < 0 {
			days = 0
		}
		supply.DaysLeft = &days
		result[medicine.ID] = supply
	}
	return result, nil
}