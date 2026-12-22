package medcare

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newPlanBackfillTestDB(t *testing.T) (*gorm.DB, MedicationBook, Medicine, MedicineBatch, Plan) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "plan-backfill.db")), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&MedicationBook{}, &Medicine{}, &MedicineBatch{}, &StockMovement{}, &StockAllocation{}, &Plan{}, &DoseEvent{}, &NotificationJob{}); err != nil {
		t.Fatal(err)
	}
	now := nowUTC()
	book := MedicationBook{Name: "补出库测试本", OwnerUserID: 1, Timezone: BeijingTimezone, Status: BookActive, CreatedAt: now, UpdatedAt: now}
	db.Create(&book)
	today := todayIn(book.Timezone)
	med := Medicine{BookID: book.ID, Name: "输液药", Category: CatInfusion, Unit: "瓶", StockQuantity: 100, Version: 1, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	db.Create(&med)
	batch := MedicineBatch{BookID: book.ID, MedicineID: med.ID, QuantityInitial: 100, QuantityRemaining: 100, ExpiryDate: addDays(today, 300), ReceivedAt: now}
	db.Create(&batch)
	plan := Plan{BookID: book.ID, MedicineID: med.ID, Title: "输液", Type: CatInfusion, DoseAmount: 1, DoseUnit: "瓶", FrequencyType: FreqDaily, Times: `["08:00"]`, StartDate: addDays(today, -3), Timezone: BeijingTimezone, Status: PlanActive, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	db.Create(&plan)
	return db, book, med, batch, plan
}

func TestFindPlanStockBackfillCandidates(t *testing.T) {
	db, book, med, _, plan := newPlanBackfillTestDB(t)
	now := nowUTC()
	mk := func(status string, delta time.Duration) DoseEvent {
		ev := DoseEvent{BookID: book.ID, PlanID: plan.ID, MedicineID: med.ID, MedicineName: med.Name, Type: CatInfusion, DoseAmount: 1, DoseUnit: "瓶", ScheduledAt: now.Add(delta), LocalDate: addDays(todayIn(book.Timezone), int(delta.Hours()/24)), LocalTime: "08:00", Status: status, Version: 1, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&ev).Error; err != nil {
			t.Fatal(err)
		}
		return ev
	}
	missed := mk(EventMissed, -24*time.Hour)
	pending := mk(EventPending, -48*time.Hour)
	_ = mk(EventPending, 24*time.Hour) // 未来，不算
	done := mk(EventDone, -72*time.Hour)
	// done 但没有出库记录：不算「待补出库」（完成时选择了不扣库存，不能追着改）
	outs, err := findPlanStockBackfillCandidates(db, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) != 2 {
		t.Fatalf("应找到 2 条待补，实际 %d", len(outs))
	}
	for _, ev := range outs {
		if ev.ID != missed.ID && ev.ID != pending.ID {
			t.Fatalf("意外候选 %+v", ev)
		}
	}
	pv := buildPlanStockBackfillPreview(db, plan)
	if pv.Count != 2 || pv.TotalDose != 2 {
		t.Fatalf("preview 应为 2 条 2 瓶：%+v", pv)
	}
	// 有 out 流水的事件即使 pending 也不该再被当成待补
	_ = done
	_ = db.Create(&StockMovement{BookID: book.ID, MedicineID: med.ID, Type: "out", QuantityDelta: -1, EventID: &pending.ID, Reason: "已出库", EntrySource: StockEntryCompletion, CreatedAt: now}).Error
	pv = buildPlanStockBackfillPreview(db, plan)
	if pv.Count != 1 {
		t.Fatalf("已有出库流水的 pending 不该算：count=%d", pv.Count)
	}
}

func planBackfillRequest(t *testing.T, db *gorm.DB, bookID, planID uint, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/backfill/:id", func(c *gin.Context) {
		c.Set("userID", uint(1))
		c.Set("bookID", bookID)
		c.Set("bookRole", RoleOwner)
		c.Set("bookMember", BookMember{BookID: bookID, UserID: 1, Role: RoleOwner})
		handleBackfillPlanStock(db)(c)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/backfill/"+itua(planID), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestHandleBackfillPlanStock(t *testing.T) {
	db, book, med, _, plan := newPlanBackfillTestDB(t)
	now := nowUTC()
	ev := DoseEvent{BookID: book.ID, PlanID: plan.ID, MedicineID: med.ID, MedicineName: med.Name, Type: CatInfusion, DoseAmount: 1, DoseUnit: "瓶", ScheduledAt: now.Add(-24 * time.Hour), LocalDate: addDays(todayIn(book.Timezone), -1), LocalTime: "08:00", Status: EventMissed, Version: 1, CreatedAt: now, UpdatedAt: now}
	db.Create(&ev)
	w := planBackfillRequest(t, db, book.ID, plan.ID, `{}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var got DoseEvent
	db.First(&got, ev.ID)
	if got.Status != EventDone {
		t.Fatalf("补后应 done: %s", got.Status)
	}
	var after Medicine
	db.First(&after, med.ID)
	if after.StockQuantity != 99 {
		t.Fatalf("库存应 100→99，实际 %v", after.StockQuantity)
	}
	var outCount int64
	db.Model(&StockMovement{}).Where("event_id = ? AND type = ?", ev.ID, "out").Count(&outCount)
	if outCount != 1 {
		t.Fatalf("应有一条 out 流水，实际 %d", outCount)
	}
	// 再补一次幂等（count=0，库存不变）
	w2 := planBackfillRequest(t, db, book.ID, plan.ID, `{}`)
	if !strings.Contains(w2.Body.String(), `"completed":0`) {
		t.Fatalf("第二次应 no-op: %s", w2.Body.String())
	}
	db.First(&after, med.ID)
	if after.StockQuantity != 99 {
		t.Fatalf("第二次不应再扣：%v", after.StockQuantity)
	}
}

func TestFindNoPlanWeekMedicines(t *testing.T) {
	db, book, med, _, plan := newPlanBackfillTestDB(t)
	old := nowUTC().AddDate(0, 0, -10)
	db.Model(&Medicine{}).Where("id = ?", med.ID).Update("created_at", old)
	db.Model(&Plan{}).Where("id = ?", plan.ID).Updates(map[string]interface{}{"status": PlanEnded, "updated_at": old})
	got, err := findNoPlanWeekMedicines(db, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != med.ID {
		t.Fatalf("应找到 1 个一周无计划药品，实际 %+v", got)
	}
	// 停用的不算
	db.Model(&Medicine{}).Where("id = ?", med.ID).Update("disabled", true)
	got, _ = findNoPlanWeekMedicines(db, book.ID)
	if len(got) != 0 {
		t.Fatalf("停用药品不该提示：%d", len(got))
	}
	db.Model(&Medicine{}).Where("id = ?", med.ID).Update("disabled", false)
	// 新建不久的药品不算
	fresh := Medicine{BookID: book.ID, Name: "新药", Category: CatOral, Unit: "片", CreatedBy: 1, CreatedAt: nowUTC(), UpdatedAt: nowUTC()}
	db.Create(&fresh)
	got, _ = findNoPlanWeekMedicines(db, book.ID)
	if len(got) != 1 || got[0].ID != med.ID {
		t.Fatalf("新药不该算一周无计划：%+v", got)
	}
	// 最近仍有进行中计划的也不算
	db.Create(&Plan{BookID: book.ID, MedicineID: med.ID, Title: "新计划", Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: `["08:00"]`, StartDate: todayIn(book.Timezone), Timezone: BeijingTimezone, Status: PlanActive, CreatedAt: nowUTC(), UpdatedAt: nowUTC()})
	got, _ = findNoPlanWeekMedicines(db, book.ID)
	if len(got) != 0 {
		t.Fatalf("有进行中计划不该提示：%d", len(got))
	}
}

func itua(v uint) string { return strconv.FormatUint(uint64(v), 10) }

// v0.7.0 复审中风险回归：改计划时只清今天及之后的 pending，过去的 pending 要留给「补出库记录」当候选。
func TestDeletePendingEventsFromKeepsPastPending(t *testing.T) {
	db, book, med, _, plan := newPlanBackfillTestDB(t)
	now := nowUTC()
	mk := func(status string, delta time.Duration) DoseEvent {
		ev := DoseEvent{BookID: book.ID, PlanID: plan.ID, MedicineID: med.ID, MedicineName: med.Name, Type: CatInfusion, DoseAmount: 1, DoseUnit: "瓶",
			ScheduledAt: now.Add(delta), LocalDate: addDays(todayIn(book.Timezone), int(delta.Hours()/24)), LocalTime: "08:00", Status: status, Version: 1, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&ev).Error; err != nil {
			t.Fatal(err)
		}
		return ev
	}
	pastPending := mk(EventPending, -48*time.Hour)
	todayPending := mk(EventPending, -time.Hour)
	futurePending := mk(EventPending, 24*time.Hour)
	pastMissed := mk(EventMissed, -72*time.Hour)
	if err := deletePendingEventsFrom(db, plan.ID, startOfToday(book.Timezone)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		id     uint
		exists bool
	}{{pastPending.ID, true}, {todayPending.ID, false}, {futurePending.ID, false}, {pastMissed.ID, true}} {
		var cnt int64
		db.Model(&DoseEvent{}).Where("id = ?", want.id).Count(&cnt)
		if (cnt == 1) != want.exists {
			t.Fatalf("event %d exists=%v want %v", want.id, cnt == 1, want.exists)
		}
	}
}
