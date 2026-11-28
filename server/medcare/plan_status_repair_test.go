package medcare

import (
	"testing"
)

// 已完成计划 + 仍挂着的待用药（用户改了疗程）：修复逻辑应复活计划而不是清事件。
func TestRepairStalePlanEventsRevivesCompletedWithPending(t *testing.T) {
	db := newPlanTestDB(t)
	if err := db.Create(&MedicationBook{ID: 1, Name: "本", Timezone: BeijingTimezone, Status: "active"}).Error; err != nil {
		t.Fatal(err)
	}
	today := todayIn(BeijingTimezone)
	plan := Plan{ID: 1, BookID: 1, MedicineID: 1, Title: "复查针剂", Type: CatInjection, DoseAmount: 1, DoseUnit: "支", FrequencyType: FreqDaily, Times: encodeJSON([]string{"08:00"}), StartDate: today, Timezone: BeijingTimezone, Status: PlanCompleted}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	ev := DoseEvent{ID: 1, BookID: 1, PlanID: 1, MedicineID: 1, MedicineName: "药", Type: CatInjection, DoseAmount: 1, DoseUnit: "支", ScheduledAt: nowUTC().Add(86400 * 1e9), LocalDate: today, LocalTime: "08:00", Status: EventPending, Version: 1}
	if err := db.Create(&ev).Error; err != nil {
		t.Fatal(err)
	}

	repairStalePlanEvents(db, 1)

	var gotPlan Plan
	if err := db.First(&gotPlan, plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotPlan.Status != PlanActive {
		t.Fatalf("带待用药的已完成计划应复活为进行中: %v", gotPlan.Status)
	}
	var cnt int64
	db.Model(&DoseEvent{}).Where("id = ?", ev.ID).Count(&cnt)
	if cnt != 1 {
		t.Fatal("复活后的计划事件不应被清理")
	}
}

// 已完成且没有待用药（真正疗程结束）：计划保持已完成。
func TestRepairStalePlanEventsKeepsFullyDone(t *testing.T) {
	db := newPlanTestDB(t)
	if err := db.Create(&MedicationBook{ID: 1, Name: "本", Timezone: BeijingTimezone, Status: "active"}).Error; err != nil {
		t.Fatal(err)
	}
	today := todayIn(BeijingTimezone)
	plan := Plan{ID: 1, BookID: 1, MedicineID: 1, Title: "旧疗程", Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: encodeJSON([]string{"08:00"}), StartDate: today, Timezone: BeijingTimezone, Status: PlanCompleted}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	repairStalePlanEvents(db, 1)
	var gotPlan Plan
	if err := db.First(&gotPlan, plan.ID).Error; err != nil {
		t.Fatal(err)
	}
	if gotPlan.Status != PlanCompleted {
		t.Fatalf("没有新安排的已完成计划不应被复活: %v", gotPlan.Status)
	}
}
