package medcare

import "testing"

func TestMedicineSupplyStatsUsesActivePlanFrequency(t *testing.T) {
	db := newPlanTestDB(t)
	today := "2026-11-28"
	meds := []Medicine{
		{BookID: 1, Name: "每日两次", Category: CatOral, Unit: "片", StockQuantity: 14, CreatedBy: 1},
		{BookID: 1, Name: "隔日一次", Category: CatOral, Unit: "片", StockQuantity: 4, CreatedBy: 1},
		{BookID: 1, Name: "暂停计划", Category: CatOral, Unit: "片", StockQuantity: 100, CreatedBy: 1},
		{BookID: 1, Name: "无计划", Category: CatOral, Unit: "片", StockQuantity: 20, CreatedBy: 1},
	}
	for i := range meds {
		if err := db.Create(&meds[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	plans := []Plan{
		{BookID: 1, MedicineID: meds[0].ID, Title: "每日两次", Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: encodeJSON([]string{"08:00", "20:00"}), StartDate: "2026-11-01", Timezone: BeijingTimezone, Status: PlanActive},
		{BookID: 1, MedicineID: meds[1].ID, Title: "隔日一次", Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqEveryNDays, IntervalDays: 2, Times: encodeJSON([]string{"08:00"}), StartDate: "2026-11-02", AnchorDate: "2026-11-02", Timezone: BeijingTimezone, Status: PlanActive},
		{BookID: 1, MedicineID: meds[2].ID, Title: "暂停计划", Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: encodeJSON([]string{"08:00"}), StartDate: "2026-11-01", Timezone: BeijingTimezone, Status: PlanPaused},
	}
	for i := range plans {
		if err := db.Create(&plans[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	stats, err := medicineSupplyStats(db, 1, meds, today)
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range []int{0, 1} {
		supply := stats[meds[index].ID]
		if supply.SevenDayUse != 14 && supply.SevenDayUse != 4 {
			t.Fatalf("药品 %d 七天用量不正确: %+v", meds[index].ID, supply)
		}
		if supply.DaysLeft == nil || *supply.DaysLeft != 7 {
			t.Fatalf("药品 %d 可用天数应为 7: %+v", meds[index].ID, supply)
		}
	}
	if stats[meds[0].ID].SevenDayUse != 14 || stats[meds[0].ID].DailyUse != 2 {
		t.Fatalf("每日两次用量不正确: %+v", stats[meds[0].ID])
	}
	if stats[meds[1].ID].SevenDayUse != 4 {
		t.Fatalf("隔日一次七天用量不正确: %+v", stats[meds[1].ID])
	}
	for _, index := range []int{2, 3} {
		if stats[meds[index].ID].DaysLeft != nil {
			t.Fatalf("暂停或无计划药品不应估算可用天数: %+v", stats[meds[index].ID])
		}
	}
}
