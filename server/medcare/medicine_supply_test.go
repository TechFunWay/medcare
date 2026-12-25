package medcare

import (
	"math"
	"testing"
)

// planDailyUse 按频率定义算日均：每天 2 次就是 2，与窗口剩余天数无关（1.71 摊薄 bug 的回归测试）。
func TestPlanDailyUseByFrequency(t *testing.T) {
	today := "2026-12-24"
	cases := []struct {
		name  string
		plan  Plan
		daily float64
		ok    bool
	}{
		{"每天两次从明天起", Plan{DoseAmount: 1, FrequencyType: FreqDaily, Times: `["08:00","12:00"]`, StartDate: "2026-12-25"}, 2, true},
		{"每天一次", Plan{DoseAmount: 1, FrequencyType: FreqDaily, Times: `["08:00"]`, StartDate: "2026-12-01"}, 1, true},
		{"每次两片一天一次", Plan{DoseAmount: 2, FrequencyType: FreqDaily, Times: `["08:00"]`, StartDate: "2026-12-01"}, 2, true},
		{"两天一次", Plan{DoseAmount: 1, FrequencyType: FreqEveryNDays, IntervalDays: 2, Times: `["08:00"]`, StartDate: "2026-12-01"}, 0.5, true},
		{"每周一三五一次", Plan{DoseAmount: 1, FrequencyType: FreqWeekly, Weekdays: `[1,3,5]`, Times: `["08:00"]`, StartDate: "2026-12-01"}, 3.0 / 7, true},
		{"每12小时", Plan{DoseAmount: 1, FrequencyType: FreqIntervalHours, IntervalHours: 12, StartDate: "2026-12-01"}, 2, true},
		{"进行中但已过期不算", Plan{DoseAmount: 4, FrequencyType: FreqDaily, Times: `["08:00"]`, StartDate: "2026-11-01", EndDate: "2026-12-23"}, 0, true},
		{"指定日期交给窗口展开", Plan{DoseAmount: 1, FrequencyType: FreqCustomDates, StartDate: "2026-12-24"}, 0, false},
	}
	for _, c := range cases {
		daily, ok := planDailyUse(c.plan, today)
		if ok != c.ok {
			t.Fatalf("%s: ok want %v got %v", c.name, c.ok, ok)
		}
		if !ok {
			continue
		}
		if math.Abs(daily-c.daily) > 1e-9 {
			t.Fatalf("%s: daily want %v got %v", c.name, c.daily, daily)
		}
	}
}

// medicineSupplyStats：完成与过期计划不产生用量；进行中的每天 2 袋计划 18 袋库存 = 够用 9 天。
func TestMedicineSupplyStatsIgnoresFinishedPlans(t *testing.T) {
	db := setupTestDB(t)
	book, med := setupBatchBook(t, db, 0)
	if err := db.Model(&med).Updates(map[string]any{"unit": "袋", "stock_quantity": 18}).Error; err != nil {
		t.Fatalf("update med: %v", err)
	}
	med.Unit = "袋"
	med.StockQuantity = 18
	now := nowUTC()
	mkPlan := func(status, times, start, end string, dose float64) {
		p := Plan{BookID: book.ID, MedicineID: med.ID, Type: CatOral, DoseAmount: dose, DoseUnit: "袋",
			FrequencyType: FreqDaily, Times: times, StartDate: start, EndDate: end, Timezone: BeijingTimezone,
			Status: status, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("create plan: %v", err)
		}
	}
	mkPlan(PlanActive, `["08:00","12:00"]`, addDays(todayIn(BeijingTimezone), 1), "", 1)      // 明天开始的每天 2 袋
	mkPlan(PlanCompleted, `["09:00","15:00","21:00"]`, "2026-11-22", "2026-12-12", 1)          // 已完成：不算
	mkPlan(PlanActive, `["07:00","11:00","19:00"]`, "2026-11-22", addDays(todayIn(BeijingTimezone), -1), 1) // 过期：不算

	stats, err := medicineSupplyStats(db, book.ID, []Medicine{med}, todayIn(BeijingTimezone))
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	s := stats[med.ID]
	if math.Abs(s.DailyUse-2) > 1e-9 {
		t.Fatalf("DailyUse want 2 got %v", s.DailyUse)
	}
	if math.Abs(s.SevenDayUse-14) > 1e-9 {
		t.Fatalf("SevenDayUse want 14 got %v", s.SevenDayUse)
	}
	if s.DaysLeft == nil || math.Abs(*s.DaysLeft-9) > 1e-9 {
		t.Fatalf("DaysLeft want 9 got %v", s.DaysLeft)
	}
}

// 药品列表的「N 个计划」只算计划中的：完成、过期、暂停都不计入。
func TestInUsePlanCountsOnlyRunning(t *testing.T) {
	db := setupTestDB(t)
	book, med := setupBatchBook(t, db, 0)
	now := nowUTC()
	today := todayIn(BeijingTimezone)
	mk := func(status, end string) {
		p := Plan{BookID: book.ID, MedicineID: med.ID, Type: CatOral, DoseAmount: 1, DoseUnit: "片",
			FrequencyType: FreqDaily, Times: `["08:00"]`, StartDate: "2026-11-22", EndDate: end, Timezone: BeijingTimezone,
			Status: status, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&p).Error; err != nil {
			t.Fatalf("create plan: %v", err)
		}
	}
	mk(PlanActive, "")                          // 计划中
	mk(PlanActive, addDays(today, 10))          // 计划中（未到期）
	mk(PlanCompleted, addDays(today, 10))       // 完成：不算
	mk(PlanActive, addDays(today, -1))          // 已过期：不算
	mk(PlanPaused, "")                          // 暂停：不算
	counts, err := inUsePlanCounts(db, book.ID, []uint{med.ID}, today)
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if counts[med.ID] != 2 {
		t.Fatalf("want 2 in-use plans got %d", counts[med.ID])
	}
}