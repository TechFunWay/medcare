package medcare

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// batchCompleteRequest 直接打 handler，绕过路由层，验证批量补记的业务行为。
func batchCompleteRequest(t *testing.T, db *gorm.DB, bookID uint, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/batch-complete", func(c *gin.Context) {
		c.Set("userID", uint(1))
		c.Set("bookID", bookID)
		c.Set("bookRole", RoleOwner)
		c.Set("bookMember", BookMember{BookID: bookID, UserID: 1, Role: RoleOwner})
		handleBatchCompleteEvents(db)(c)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/batch-complete", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

// setupBatchBook 造一本带成员、药品与库存批次的用药本。
func setupBatchBook(t *testing.T, db *gorm.DB, stock float64) (MedicationBook, Medicine) {
	t.Helper()
	now := nowUTC()
	book := MedicationBook{Name: "测试本", CareRecipientName: "用药人", OwnerUserID: 1, Status: BookActive, Timezone: BeijingTimezone, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&book).Error; err != nil {
		t.Fatalf("create book: %v", err)
	}
	db.Create(&BookMember{BookID: book.ID, UserID: 1, Role: RoleOwner, JoinedAt: now, CreatedAt: now, UpdatedAt: now})
	med := Medicine{BookID: book.ID, Name: "测试药", Category: CatOral, Unit: "片", StockQuantity: stock, Version: 1, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&med).Error; err != nil {
		t.Fatalf("create medicine: %v", err)
	}
	if stock > 0 {
		batch := MedicineBatch{BookID: book.ID, MedicineID: med.ID, QuantityInitial: stock, QuantityRemaining: stock, ExpiryDate: addDays(todayIn(BeijingTimezone), 200), ReceivedAt: now}
		if err := db.Create(&batch).Error; err != nil {
			t.Fatalf("create batch: %v", err)
		}
	}
	return book, med
}

func createBatchEvent(t *testing.T, db *gorm.DB, bookID, medicineID uint, status string) DoseEvent {
	t.Helper()
	now := nowUTC()
	ev := DoseEvent{
		BookID: bookID, MedicineID: medicineID, MedicineName: "测试药", Type: CatOral,
		DoseAmount: 1, DoseUnit: "片", ScheduledAt: now.Add(-time.Hour), LocalDate: todayIn(BeijingTimezone), LocalTime: "08:00",
		Status: status, Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&ev).Error; err != nil {
		t.Fatalf("create event: %v", err)
	}
	return ev
}

// 批量补记的核心场景：过去某天忘了点完成，事后一次把几条一起补上，库存照扣。
func TestBatchCompleteMarksAllAndDeductsStock(t *testing.T) {
	db := setupReliabilityDB(t)
	book, med := setupBatchBook(t, db, 10)
	e1 := createBatchEvent(t, db, book.ID, med.ID, EventMissed)
	e2 := createBatchEvent(t, db, book.ID, med.ID, EventPending)

	w := batchCompleteRequest(t, db, book.ID, `{"ids":[`+idParam(e1.ID)+`,`+idParam(e2.ID)+`]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("批量补记 status = %d, body=%s", w.Code, w.Body.String())
	}
	for _, id := range []uint{e1.ID, e2.ID} {
		var got DoseEvent
		if err := db.First(&got, id).Error; err != nil {
			t.Fatalf("read event %d: %v", id, err)
		}
		if got.Status != EventDone {
			t.Fatalf("事件 %d 未补记完成: status=%s", id, got.Status)
		}
		if got.CompletedAt == nil {
			t.Fatalf("事件 %d 缺完成时间", id)
		}
	}
	// 原来是漏服的，补记后要保留「补记完成」标记。
	var got DoseEvent
	if err := db.First(&got, e1.ID).Error; err != nil {
		t.Fatalf("read event: %v", err)
	}
	if !got.WasMissed {
		t.Fatalf("漏服补记后应保留补记标记")
	}
	// 两条各扣一片，库存 10 → 8。
	var after Medicine
	if err := db.First(&after, med.ID).Error; err != nil {
		t.Fatalf("read medicine: %v", err)
	}
	if after.StockQuantity != 8 {
		t.Fatalf("批量补记后库存 = %v, want 8", after.StockQuantity)
	}
}

// 一条失败不影响其它条：库存不足的那条报 2002，其余照常补记。
func TestBatchCompletePartialFailureKeepsOthers(t *testing.T) {
	db := setupReliabilityDB(t)
	book, med := setupBatchBook(t, db, 1)
	e1 := createBatchEvent(t, db, book.ID, med.ID, EventMissed)
	e2 := createBatchEvent(t, db, book.ID, med.ID, EventMissed)

	w := batchCompleteRequest(t, db, book.ID, `{"ids":[`+idParam(e1.ID)+`,`+idParam(e2.ID)+`]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("批量补记 status = %d, body=%s", w.Code, w.Body.String())
	}
	var first DoseEvent
	if err := db.First(&first, e1.ID).Error; err != nil {
		t.Fatalf("read event: %v", err)
	}
	if first.Status != EventDone {
		t.Fatalf("库存充足的一条应补记成功: status=%s", first.Status)
	}
	var second DoseEvent
	if err := db.First(&second, e2.ID).Error; err != nil {
		t.Fatalf("read event: %v", err)
	}
	if second.Status != EventMissed {
		t.Fatalf("库存不足的一条应保持漏服: status=%s", second.Status)
	}
	if !strings.Contains(w.Body.String(), `"code":2002`) {
		t.Fatalf("失败项应带库存不足错误码 2002, body=%s", w.Body.String())
	}
}

// 已经是完成状态的事件按幂等处理，不重复扣库存。
func TestBatchCompleteSkipsAlreadyDoneWithoutDeducting(t *testing.T) {
	db := setupReliabilityDB(t)
	book, med := setupBatchBook(t, db, 10)
	e1 := createBatchEvent(t, db, book.ID, med.ID, EventMissed)
	done := createBatchEvent(t, db, book.ID, med.ID, EventMissed)
	now := nowUTC()
	if err := db.Model(&DoseEvent{}).Where("id = ?", done.ID).Updates(map[string]interface{}{"status": EventDone, "completed_at": &now}).Error; err != nil {
		t.Fatalf("mark done: %v", err)
	}

	w := batchCompleteRequest(t, db, book.ID, `{"ids":[`+idParam(e1.ID)+`,`+idParam(done.ID)+`]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("批量补记 status = %d, body=%s", w.Code, w.Body.String())
	}
	var after Medicine
	if err := db.First(&after, med.ID).Error; err != nil {
		t.Fatalf("read medicine: %v", err)
	}
	if after.StockQuantity != 9 {
		t.Fatalf("已完成的事件不应重复扣库存, 库存 = %v, want 9", after.StockQuantity)
	}
}

// 属于别的用药本的事件不能被补记（数据边界按 book_id 隔离）。
func TestBatchCompleteRejectsOtherBookEvent(t *testing.T) {
	db := setupReliabilityDB(t)
	book, med := setupBatchBook(t, db, 10)
	other := MedicationBook{Name: "另一本", CareRecipientName: "别人", OwnerUserID: 2, Status: BookActive, Timezone: BeijingTimezone, CreatedAt: nowUTC(), UpdatedAt: nowUTC()}
	if err := db.Create(&other).Error; err != nil {
		t.Fatalf("create other book: %v", err)
	}
	ev := DoseEvent{BookID: other.ID, MedicineID: med.ID, MedicineName: "测试药", Type: CatOral, DoseAmount: 1, DoseUnit: "片",
		ScheduledAt: nowUTC().Add(-time.Hour), LocalDate: todayIn(BeijingTimezone), LocalTime: "08:00", Status: EventMissed, Version: 1}
	if err := db.Create(&ev).Error; err != nil {
		t.Fatalf("create event: %v", err)
	}

	w := batchCompleteRequest(t, db, book.ID, `{"ids":[`+idParam(ev.ID)+`]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("批量补记 status = %d, body=%s", w.Code, w.Body.String())
	}
	var got DoseEvent
	if err := db.First(&got, ev.ID).Error; err != nil {
		t.Fatalf("read event: %v", err)
	}
	if got.Status != EventMissed {
		t.Fatalf("别的用药本的事件不应被补记: status=%s", got.Status)
	}
}

// 没有「点完成」权限的人不能批量补记。
func TestBatchCompleteRequiresRecordPermission(t *testing.T) {
	db := setupReliabilityDB(t)
	book, med := setupBatchBook(t, db, 10)
	ev := createBatchEvent(t, db, book.ID, med.ID, EventMissed)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/batch-complete", func(c *gin.Context) {
		c.Set("userID", uint(2))
		c.Set("bookID", book.ID)
		c.Set("bookRole", RoleMember)
		// 只给查看能力，不给「用药记录 · 点完成」
		c.Set("bookMember", BookMember{BookID: book.ID, UserID: 2, Role: RoleMember, Permissions: `["today:view"]`})
		handleBatchCompleteEvents(db)(c)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/batch-complete", strings.NewReader(`{"ids":[`+idParam(ev.ID)+`]}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("无权限时 status = %d, want 403, body=%s", w.Code, w.Body.String())
	}
	var got DoseEvent
	if err := db.First(&got, ev.ID).Error; err != nil {
		t.Fatalf("read event: %v", err)
	}
	if got.Status != EventMissed {
		t.Fatalf("无权限时事件不应被补记: status=%s", got.Status)
	}
}
