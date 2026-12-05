package medcare

import (
	"testing"
	"time"

	"gorm.io/gorm"
)

func createReminderPref(t *testing.T, db *gorm.DB, pref UserPreference) {
	t.Helper()
	lead := pref.LeadReminderEnabled
	due := pref.DueReminderEnabled
	overdue := pref.OverdueReminderEnabled
	inapp := pref.InAppNotifyEnabled
	if err := db.Create(&pref).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&pref).Updates(map[string]interface{}{
		"lead_reminder_enabled":    lead,
		"due_reminder_enabled":     due,
		"overdue_reminder_enabled": overdue,
		"in_app_notify_enabled":    inapp,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func setupReminderToggleDB(t *testing.T) (*gorm.DB, DoseEvent, BookMember) {
	t.Helper()
	db := newPlanTestDB(t)
	if err := db.AutoMigrate(&BookMember{}, &UserPreference{}, &NotificationChannel{}); err != nil {
		t.Fatal(err)
	}
	now := nowUTC()
	today := todayIn(BeijingTimezone)
	plan := Plan{ID: 1, BookID: 1, MedicineID: 1, Title: "测试计划", Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: encodeJSON([]string{"08:00"}), StartDate: today, Timezone: BeijingTimezone, Status: PlanActive, NotificationsEnabled: true}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	event := DoseEvent{ID: 1, BookID: 1, PlanID: 1, MedicineID: 1, MedicineName: "测试药", Type: CatOral, DoseAmount: 1, DoseUnit: "片", ScheduledAt: now.Add(time.Hour), LocalDate: today, LocalTime: "10:00", Status: EventPending, Version: 1}
	if err := db.Create(&event).Error; err != nil {
		t.Fatal(err)
	}
	member := BookMember{ID: 1, BookID: 1, UserID: 1, Role: "owner", NotificationsEnabled: true}
	if err := db.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	return db, event, member
}

func TestEnsureEventJobsRespectsReminderToggles(t *testing.T) {
	db, event, _ := setupReminderToggleDB(t)
	pref := UserPreference{UserID: 1, Timezone: BeijingTimezone, LeadReminderEnabled: false, DueReminderEnabled: true, OverdueReminderEnabled: false, InAppNotifyEnabled: true, LeadMinutes: 10, OverdueFirstMinutes: 15, OverdueRepeatMinutes: 60}
	createReminderPref(t, db, pref)

	ensureEventJobs(db, event)
	var jobs []NotificationJob
	if err := db.Where("recipient_user_id = ?", 1).Find(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Kind != JobDue {
		t.Fatalf("只应生成到时提醒: %+v", jobs)
	}
}

func TestRefreshMemberReminderJobsRebuildsEnabledKinds(t *testing.T) {
	db, event, _ := setupReminderToggleDB(t)
	pref := UserPreference{UserID: 1, Timezone: BeijingTimezone, LeadReminderEnabled: true, DueReminderEnabled: false, OverdueReminderEnabled: true, InAppNotifyEnabled: true, LeadMinutes: 10, OverdueFirstMinutes: 15, OverdueRepeatMinutes: 60}
	createReminderPref(t, db, pref)
	now := nowUTC()
	jobs := []NotificationJob{
		{BookID: 1, RecipientUserID: 1, ChannelID: 0, ChannelType: ChannelInApp, EventID: &event.ID, Kind: JobLead, RunAt: now.Add(30 * time.Minute), Status: JobPending, DedupeKey: "event:1:lead:member:1:channel:0"},
		{BookID: 1, RecipientUserID: 1, ChannelID: 0, ChannelType: ChannelInApp, EventID: &event.ID, Kind: JobDue, RunAt: now.Add(time.Hour), Status: JobPending, DedupeKey: "event:1:due:member:1:channel:0"},
	}
	if err := db.Create(&jobs).Error; err != nil {
		t.Fatal(err)
	}

	refreshMemberReminderJobs(db, 1)
	var lead, due NotificationJob
	if err := db.Where("dedupe_key = ?", jobs[0].DedupeKey).First(&lead).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("dedupe_key = ?", jobs[1].DedupeKey).First(&due).Error; err != nil {
		t.Fatal(err)
	}
	if lead.Status != JobPending {
		t.Fatalf("开启的提前提醒应保留或重建: %+v", lead)
	}
	if due.Status != JobCanceled {
		t.Fatalf("关闭的到时提醒应取消: %+v", due)
	}
}

func TestRunOverdueRemindersSkipsDisabled(t *testing.T) {
	db, event, _ := setupReminderToggleDB(t)
	event.ScheduledAt = nowUTC().Add(-time.Hour)
	if err := db.Save(&event).Error; err != nil {
		t.Fatal(err)
	}
	pref := UserPreference{UserID: 1, Timezone: BeijingTimezone, LeadReminderEnabled: true, DueReminderEnabled: true, OverdueReminderEnabled: false, InAppNotifyEnabled: true, LeadMinutes: 10, OverdueFirstMinutes: 15, OverdueRepeatMinutes: 60}
	createReminderPref(t, db, pref)
	oldDB := realtimeDB
	realtimeDB = db
	defer func() { realtimeDB = oldDB }()

	runOverdueReminders()
	var count int64
	db.Model(&NotificationJob{}).Where("kind = ?", JobReminderBatch).Count(&count)
	if count != 0 {
		t.Fatalf("关闭超时提醒后不应生成聚合提醒，实际 %d 条", count)
	}
}

func TestSavePreferencePersistsDisabledReminderToggles(t *testing.T) {
	db := newPlanTestDB(t)
	if err := db.AutoMigrate(&UserPreference{}); err != nil {
		t.Fatal(err)
	}
	pref := getPreferences(db, 1)
	pref.LeadReminderEnabled = false
	pref.DueReminderEnabled = false
	pref.OverdueReminderEnabled = false
	if err := db.Save(&pref).Error; err != nil {
		t.Fatal(err)
	}
	got := getPreferences(db, 1)
	if got.LeadReminderEnabled || got.DueReminderEnabled || got.OverdueReminderEnabled {
		t.Fatalf("Save 应持久化关闭状态: %+v", got)
	}
}

func TestReminderKindEnabled(t *testing.T) {
	pref := UserPreference{LeadReminderEnabled: false, DueReminderEnabled: true, OverdueReminderEnabled: false}
	if reminderKindEnabled(pref, JobLead) {
		t.Fatal("提前提醒应关闭")
	}
	if !reminderKindEnabled(pref, JobDue) {
		t.Fatal("到时提醒应开启")
	}
	if reminderKindEnabled(pref, JobOverdue1) || reminderKindEnabled(pref, JobReminderBatch) {
		t.Fatal("超时提醒应关闭")
	}
}

// 关闭站内通知后，提前/到时提醒只落外部渠道，不再写站内任务。
func TestEnsureEventJobsSkipsInAppWhenDisabled(t *testing.T) {
	db, event, _ := setupReminderToggleDB(t)
	if err := db.Create(&NotificationChannel{UserID: 1, Type: ChannelDingTalk, Name: "钉钉", Enabled: true, Status: "active", ConfigEncrypted: "unused"}).Error; err != nil {
		t.Fatal(err)
	}
	createReminderPref(t, db, UserPreference{UserID: 1, Timezone: BeijingTimezone, LeadReminderEnabled: true, DueReminderEnabled: true, OverdueReminderEnabled: true, InAppNotifyEnabled: false, LeadMinutes: 10, OverdueFirstMinutes: 15, OverdueRepeatMinutes: 60})

	ensureEventJobs(db, event)
	var jobs []NotificationJob
	if err := db.Find(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if j.ChannelType == ChannelInApp {
			t.Fatalf("关闭站内开关后不应生成站内任务: %+v", jobs)
		}
	}
	if len(jobs) != 2 {
		t.Fatalf("应只剩钉钉 lead+due 两条: %+v", jobs)
	}
}
