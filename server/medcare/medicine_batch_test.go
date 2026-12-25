package medcare

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"smallgo/server/database"
)

func batchDisabledRequest(t *testing.T, db *gorm.DB, bookID uint, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/batch-disabled", func(c *gin.Context) {
		c.Set("userID", uint(1))
		c.Set("bookID", bookID)
		c.Set("bookRole", RoleOwner)
		c.Set("bookMember", BookMember{BookID: bookID, UserID: 1, Role: RoleOwner})
		handleBatchSetMedicinesDisabled(db)(c)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/batch-disabled", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

// TestBatchSetMedicinesDisabled 验证批量停用：跳过已是目标状态、只动本用药本、重复调用幂等、空选 400。
func TestBatchSetMedicinesDisabled(t *testing.T) {
	db := setupTestDB(t)
	book, med := setupBatchBook(t, db, 0)
	now := nowUTC()
	other := Medicine{BookID: book.ID, Name: "第二支", Category: CatOral, Unit: "支", Version: 1, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&other).Error; err != nil {
		t.Fatalf("create other: %v", err)
	}
	disabled := Medicine{BookID: book.ID, Name: "已停用", Category: CatOral, Unit: "片", Disabled: true, Version: 1, CreatedBy: 1, UpdatedBy: 1, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&disabled).Error; err != nil {
		t.Fatalf("create disabled: %v", err)
	}
	foreign := MedicationBook{Name: "另一本", CareRecipientName: "用药人", OwnerUserID: 2, Status: BookActive, Timezone: BeijingTimezone, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatalf("create foreign book: %v", err)
	}
	fmed := Medicine{BookID: foreign.ID, Name: "别本药", Category: CatOral, Unit: "片", Version: 1, CreatedBy: 2, UpdatedBy: 2, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&fmed).Error; err != nil {
		t.Fatalf("create foreign med: %v", err)
	}

	body := func(disabled bool, ids ...uint) string {
		return fmt.Sprintf(`{"disabled":%v,"ids":[%s]}`, disabled, joinIDs(ids))
	}

	// 空选 400
	if w := batchDisabledRequest(t, db, book.ID, body(true)); w.Code != http.StatusBadRequest {
		t.Fatalf("empty ids: want 400 got %d", w.Code)
	}

	// 停用 4 个（含 1 个已停用 + 1 个别本药）：只有本本未停用的 2 个变更
	w := batchDisabledRequest(t, db, book.ID, body(true, med.ID, other.ID, disabled.ID, fmed.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("disable: want 200 got %d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"changed":2`) {
		t.Fatalf("expected changed=2 got %s", w.Body.String())
	}
	var medRow, otherRow, fmedRow Medicine
	db.First(&medRow, med.ID)
	db.First(&otherRow, other.ID)
	db.First(&fmedRow, fmed.ID)
	if !medRow.Disabled || !otherRow.Disabled {
		t.Fatalf("expected disabled: med=%v other=%v", medRow.Disabled, otherRow.Disabled)
	}
	if fmedRow.Disabled {
		t.Fatal("foreign book medicine must not change")
	}
	// 审计只记实际发生变化的 2 条：不包括已是停用状态的那条，也不包括别本药
	var disableAudits []database.AuditLog
	if err := db.Where("action = ? AND target_id IN ?", "medcare_medicine_disable", []uint{med.ID, other.ID, disabled.ID, fmed.ID}).Find(&disableAudits).Error; err != nil {
		t.Fatalf("query disable audits: %v", err)
	}
	if len(disableAudits) != 2 {
		t.Fatalf("disable audits: want 2 got %d (%+v)", len(disableAudits), disableAudits)
	}
	for _, a := range disableAudits {
		if a.TargetID != med.ID && a.TargetID != other.ID {
			t.Fatalf("unexpected disable audit target %d", a.TargetID)
		}
	}

	// 重复停用：changed=0 幂等，且不新增审计
	if w = batchDisabledRequest(t, db, book.ID, body(true, med.ID, other.ID)); !strings.Contains(w.Body.String(), `"changed":0`) {
		t.Fatalf("idempotent: want changed=0 got %s", w.Body.String())
	}
	var disableAuditCount int64
	db.Model(&database.AuditLog{}).Where("action = ? AND target_id IN ?", "medcare_medicine_disable", []uint{med.ID, other.ID}).Count(&disableAuditCount)
	if disableAuditCount != 2 {
		t.Fatalf("repeat disable must not add audit: want 2 got %d", disableAuditCount)
	}

	// 批量启用回来（含之前已停用的那条）
	if w = batchDisabledRequest(t, db, book.ID, body(false, med.ID, other.ID, disabled.ID)); !strings.Contains(w.Body.String(), `"changed":3`) {
		t.Fatalf("enable: want changed=3 got %s", w.Body.String())
	}
	db.First(&medRow, med.ID)
	if medRow.Disabled {
		t.Fatal("expected enabled after batch")
	}
	// 启用 3 条（含之前已停用的那条）：审计也只记这 3 条，别本药不记
	var enableAudits []database.AuditLog
	if err := db.Where("action = ? AND target_id IN ?", "medcare_medicine_enable", []uint{med.ID, other.ID, disabled.ID, fmed.ID}).Find(&enableAudits).Error; err != nil {
		t.Fatalf("query enable audits: %v", err)
	}
	if len(enableAudits) != 3 {
		t.Fatalf("enable audits: want 3 got %d", len(enableAudits))
	}
	for _, a := range enableAudits {
		if a.TargetID == fmed.ID {
			t.Fatal("foreign book medicine must not get audit")
		}
	}
}

func joinIDs(ids []uint) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf("%d", id))
	}
	return strings.Join(parts, ",")
}
