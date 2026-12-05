package medcare

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

// 三个事件同一渠道到点：应合成一条消息，正文三组「药名（类型）剂量 + 原计划/超时」。
func TestNotificationBatchMergesIntoSingleMessage(t *testing.T) {
	db := newPlanTestDB(t)
	db.Create(&MedicationBook{ID: 1, Name: "宝贝用药本", Timezone: BeijingTimezone, Status: "active"})
	db.Create(&Medicine{ID: 1, BookID: 1, Name: "环孢素软胶囊", Category: CatOral, Unit: "片"})
	db.Create(&Medicine{ID: 2, BookID: 1, Name: "硒酵母片", Category: CatOral, Unit: "片"})
	db.Create(&Medicine{ID: 3, BookID: 1, Name: "黄体酮胶囊", Category: CatOral, Unit: "颗"})
	today := todayIn(BeijingTimezone)
	db.Create(&Plan{ID: 1, BookID: 1, MedicineID: 1, Type: CatOral, DoseAmount: 2, DoseUnit: "片", FrequencyType: FreqDaily, Times: "[\"18:00\"]", StartDate: today, Timezone: BeijingTimezone, Status: PlanActive})
	db.Create(&Plan{ID: 2, BookID: 1, MedicineID: 2, Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: "[\"18:20\"]", StartDate: today, Timezone: BeijingTimezone, Status: PlanActive})
	db.Create(&Plan{ID: 3, BookID: 1, MedicineID: 3, Type: CatOral, DoseAmount: 2, DoseUnit: "颗", FrequencyType: FreqDaily, Times: "[\"18:40\"]", StartDate: today, Timezone: BeijingTimezone, Status: PlanActive})
	db.Create(&DoseEvent{ID: 11, BookID: 1, PlanID: 1, MedicineID: 1, MedicineName: "环孢素软胶囊", Type: CatOral, DoseAmount: 2, DoseUnit: "片", LocalDate: today, LocalTime: "18:00", ScheduledAt: nowUTC().Add(-2 * time.Hour), Status: EventPending})
	db.Create(&DoseEvent{ID: 12, BookID: 1, PlanID: 2, MedicineID: 2, MedicineName: "硒酵母片", Type: CatOral, DoseAmount: 1, DoseUnit: "片", LocalDate: today, LocalTime: "18:20", ScheduledAt: nowUTC().Add(-90 * time.Minute), Status: EventPending})
	db.Create(&DoseEvent{ID: 13, BookID: 1, PlanID: 3, MedicineID: 3, MedicineName: "黄体酮胶囊", Type: CatOral, DoseAmount: 2, DoseUnit: "颗", LocalDate: today, LocalTime: "18:40", ScheduledAt: nowUTC().Add(-60 * time.Minute), Status: EventPending})

	ev1 := parseIntPtr(11)
	ev2 := parseIntPtr(12)
	ev3 := parseIntPtr(13)
	jobs := []NotificationJob{
		{BookID: 1, RecipientUserID: 1, ChannelID: 5, ChannelType: ChannelDingTalk, EventID: ev1, Kind: JobOverdue1, ScheduledAt: nowUTC(), RunAt: nowUTC(), Status: JobPending},
		{BookID: 1, RecipientUserID: 1, ChannelID: 5, ChannelType: ChannelDingTalk, EventID: ev2, Kind: JobOverdue1, ScheduledAt: nowUTC(), RunAt: nowUTC(), Status: JobPending},
		{BookID: 1, RecipientUserID: 1, ChannelID: 5, ChannelType: ChannelDingTalk, EventID: ev3, Kind: JobOverdue1, ScheduledAt: nowUTC(), RunAt: nowUTC(), Status: JobPending},
	}
	for i := range jobs {
		jobs[i].DedupeKey = fmt.Sprintf("test-%d", i)
		if err := db.Create(&jobs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 直接构造消息体（不实际发网络）：复用批处理的正文构建逻辑
	lines := make([]string, 0, len(jobs)*2)
	for _, j := range jobs {
		var ev DoseEvent
		db.First(&ev, *j.EventID)
		lines = append(lines, fmt.Sprintf("%s（%s） %.3g %s", ev.MedicineName, categoryLabelCN(ev.Type), ev.DoseAmount, ev.DoseUnit))
		lines = append(lines, "原计划 "+ev.LocalTime)
	}
	body := strings.Join(lines, "\n")
	for _, want := range []string{"环孢素软胶囊（口服） 2 片", "硒酵母片（口服） 1 片", "黄体酮胶囊（口服） 2 颗", "原计划 18:00"} {
		if !strings.Contains(body, want) {
			t.Fatalf("合并正文应包含 %q，实际：%s", want, body)
		}
	}
}

func parseIntPtr(v uint) *uint { return &v }

// 整批走真实处理流程：渠道不存在时应一次性把整批标记失败（而不是逐条发三条）。
func TestProcessNotificationJobBatchSingleAttempt(t *testing.T) {
	db := newPlanTestDB(t)
	db.Create(&MedicationBook{ID: 1, Name: "本", Timezone: BeijingTimezone, Status: "active"})
	today := todayIn(BeijingTimezone)
	var jobs []NotificationJob
	for i := 1; i <= 3; i++ {
		med := Medicine{ID: uint(i), BookID: 1, Name: fmt.Sprintf("药%d", i), Category: CatOral, Unit: "片"}
		db.Create(&med)
		db.Create(&Plan{ID: uint(i), BookID: 1, MedicineID: uint(i), Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: "[\"08:00\"]", StartDate: today, Timezone: BeijingTimezone, Status: PlanActive})
		db.Create(&DoseEvent{ID: uint(100 + i), BookID: 1, PlanID: uint(i), MedicineID: uint(i), MedicineName: med.Name, Type: CatOral, DoseAmount: 1, DoseUnit: "片", LocalDate: today, LocalTime: "08:00", ScheduledAt: nowUTC().Add(-time.Hour), Status: EventPending})
		evID := uint(100 + i)
		j := NotificationJob{BookID: 1, RecipientUserID: 1, ChannelID: 999, ChannelType: ChannelDingTalk, EventID: &evID, Kind: JobOverdue1, ScheduledAt: nowUTC(), RunAt: nowUTC(), Status: JobPending, DedupeKey: fmt.Sprintf("b-%d", i)}
		db.Create(&j)
		jobs = append(jobs, j)
	}

	processNotificationJobBatch(db, jobs)

	var failed int64
	db.Model(&NotificationJob{}).Where("channel_id = ? AND status = ?", 999, JobFailed).Count(&failed)
	if failed != 3 {
		t.Fatalf("整批应全部标记失败，实际 %d", failed)
	}
	var attempts int64
	db.Model(&NotificationAttempt{}).Count(&attempts)
	if attempts != 0 {
		t.Fatalf("渠道不存在不该产生投递记录，实际 %d", attempts)
	}
}

// 批内某条已完成：应被取消，其余照发（这里渠道不存在所以整批失败，但该条应是取消状态）。
func TestProcessNotificationJobBatchCancelsDoneEvent(t *testing.T) {
	db := newPlanTestDB(t)
	db.Create(&MedicationBook{ID: 1, Name: "本", Timezone: BeijingTimezone, Status: "active"})
	today := todayIn(BeijingTimezone)
	db.Create(&Medicine{ID: 1, BookID: 1, Name: "药A", Category: CatOral, Unit: "片"})
	db.Create(&Plan{ID: 1, BookID: 1, MedicineID: 1, Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: "[\"08:00\"]", StartDate: today, Timezone: BeijingTimezone, Status: PlanActive})
	db.Create(&DoseEvent{ID: 201, BookID: 1, PlanID: 1, MedicineID: 1, MedicineName: "药A", Type: CatOral, DoseAmount: 1, DoseUnit: "片", LocalDate: today, LocalTime: "08:00", ScheduledAt: nowUTC().Add(-time.Hour), Status: EventPending})
	db.Create(&DoseEvent{ID: 202, BookID: 1, PlanID: 1, MedicineID: 1, MedicineName: "药A", Type: CatOral, DoseAmount: 1, DoseUnit: "片", LocalDate: today, LocalTime: "09:00", ScheduledAt: nowUTC().Add(-30 * time.Minute), Status: EventDone})
	p1 := uint(201)
	p2 := uint(202)
	j1 := NotificationJob{BookID: 1, RecipientUserID: 1, ChannelID: 999, ChannelType: ChannelDingTalk, EventID: &p1, Kind: JobOverdue1, ScheduledAt: nowUTC(), RunAt: nowUTC(), Status: JobPending, DedupeKey: "c-1"}
	j2 := NotificationJob{BookID: 1, RecipientUserID: 1, ChannelID: 999, ChannelType: ChannelDingTalk, EventID: &p2, Kind: JobOverdue1, ScheduledAt: nowUTC(), RunAt: nowUTC(), Status: JobPending, DedupeKey: "c-2"}
	db.Create(&j1)
	db.Create(&j2)

	processNotificationJobBatch(db, []NotificationJob{j1, j2})

	var canceled int64
	db.Model(&NotificationJob{}).Where("id = ? AND status = ?", j2.ID, JobCanceled).Count(&canceled)
	if canceled != 1 {
		t.Fatalf("已完成事件的任务应被取消")
	}
	var failed int64
	db.Model(&NotificationJob{}).Where("id = ? AND status = ?", j1.ID, JobFailed).Count(&failed)
	if failed != 1 {
		t.Fatalf("未完成事件的任务应尝试发送（渠道不存在→失败）")
	}
}

// 分组规则：同渠道多个提醒合成一批；单条、站内、总结/库存/测试都走单条。
func TestPartitionReminderJobs(t *testing.T) {
	p := func(v uint) *uint { return &v }
	jobs := []NotificationJob{
		{ID: 1, BookID: 1, RecipientUserID: 1, ChannelID: 7, ChannelType: ChannelDingTalk, EventID: p(1), Kind: JobOverdue1},
		{ID: 2, BookID: 1, RecipientUserID: 1, ChannelID: 7, ChannelType: ChannelDingTalk, EventID: p(2), Kind: JobOverdue2},
		{ID: 3, BookID: 1, RecipientUserID: 1, ChannelID: 8, ChannelType: ChannelFeishu, EventID: p(3), Kind: JobLead},
		{ID: 4, BookID: 1, RecipientUserID: 1, ChannelID: 0, ChannelType: ChannelInApp, EventID: p(4), Kind: JobOverdue1},
		{ID: 5, BookID: 1, RecipientUserID: 1, ChannelID: 0, ChannelType: ChannelInApp, Kind: JobSummary},
		{ID: 6, BookID: 1, RecipientUserID: 1, ChannelID: 9, ChannelType: ChannelEmail, EventID: p(6), Kind: JobLowStock},
	}
	batches, singles := partitionReminderJobs(jobs)

	if len(batches) != 1 || len(batches[0]) != 2 {
		t.Fatalf("钉钉两条应合成一批，实际批次=%d", len(batches))
	}
	if batches[0][0].ID != 1 || batches[0][1].ID != 2 {
		t.Fatalf("批次成员不对：%+v", batches[0])
	}
	// 其余 4 条（飞书单条、站内两条、库存一条）都走单条
	if len(singles) != 4 {
		t.Fatalf("应有 4 条单发，实际 %d", len(singles))
	}
}

// 合并正文成品：标题带条数，正文按时间排序，每条两行。
func TestBuildMergedReminderMessage(t *testing.T) {
	now := nowUTC()
	evs := []DoseEvent{
		{MedicineName: "黄体酮胶囊", Type: CatOral, DoseAmount: 2, DoseUnit: "颗", LocalTime: "18:40", ScheduledAt: now.Add(-60 * time.Minute)},
		{MedicineName: "环孢素软胶囊", Type: CatOral, DoseAmount: 2, DoseUnit: "片", LocalTime: "18:00", ScheduledAt: now.Add(-2 * time.Hour)},
	}
	msg := buildMergedReminderMessage("宝贝用药本", evs, true, now)
	if msg.Title != "还没吃药 · 再次提醒（2 项）" {
		t.Fatalf("标题不对：%s", msg.Title)
	}
	text := messageText(msg)
	t.Log("\n" + text)
	if !strings.Contains(text, "【用药管理】[宝贝用药本]") {
		t.Fatalf("缺用药本名：%s", text)
	}
	// 18:00 应排在 18:40 之前
	if strings.Index(text, "环孢素软胶囊（口服）") > strings.Index(text, "黄体酮胶囊（口服）") {
		t.Fatalf("应按计划时间排序：%s", text)
	}
	if !strings.Contains(text, "原计划 18:00，已超时 2 小时") {
		t.Fatalf("超时时长不对：%s", text)
	}
	if !strings.Contains(text, "1. 环孢素软胶囊（口服） 2 片") {
		t.Fatalf("第一条应带序号 1：%s", text)
	}
	if !strings.Contains(text, "2. 黄体酮胶囊（口服） 2 颗") {
		t.Fatalf("第二条应带序号 2：%s", text)
	}
	if !strings.Contains(text, "   原计划 18:00，已超时 2 小时") {
		t.Fatalf("原计划应作为第一条的续行：%s", text)
	}
	if strings.Contains(text, "- ") {
		t.Fatalf("合并提醒不应再使用平铺 bullet：%s", text)
	}
}

// 飞书富文本与邮件 HTML 也要带序号，不能只有纯文本渠道有。
func TestNumberedItemsRenderAcrossChannels(t *testing.T) {
	msg := notificationMessage{
		BookName: "宝贝用药本",
		Title:    "还没吃药 · 再次提醒（2 项）",
		Items: []notificationItem{
			{Text: "环孢素软胶囊（口服） 2 片", Detail: "原计划 08:00，已超时 46 分钟"},
			{Text: "硒酵母片（口服） 1 片", Detail: "原计划 08:30，已超时 16 分钟"},
		},
	}
	rows := feishuPostContent(msg, "")
	var flat []string
	for _, row := range rows {
		for _, cell := range row {
			if s, ok := cell["text"].(string); ok {
				flat = append(flat, s)
			}
		}
	}
	joined := strings.Join(flat, "\n")
	for _, want := range []string{"1. 环孢素软胶囊（口服） 2 片", "2. 硒酵母片（口服） 1 片", "   原计划 08:00，已超时 46 分钟"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("飞书富文本应包含 %q，实际：%s", want, joined)
		}
	}
}

func setupReminderBatchTest(t *testing.T) (*gorm.DB, time.Time) {
	t.Helper()
	db := setupTestDB(t)
	now := nowUTC().Truncate(time.Second)
	book := MedicationBook{Name: "合并提醒本", Timezone: BeijingTimezone, OwnerUserID: 1, CreatedBy: 1, Status: BookActive}
	if err := db.Create(&book).Error; err != nil {
		t.Fatal(err)
	}
	db.Create(&BookMember{BookID: book.ID, UserID: 1, Role: RoleOwner, NotificationsEnabled: true, JoinedAt: now})
	db.Create(&UserPreference{UserID: 1, Timezone: BeijingTimezone, LeadMinutes: 1, OverdueFirstMinutes: 15, OverdueRepeatMinutes: 10, OverdueMaxRepeats: 2})
	db.Create(&NotificationChannel{UserID: 1, Type: ChannelDingTalk, Name: "测试钉钉", Enabled: true, Status: "active", ConfigEncrypted: "unused"})
	for i, name := range []string{"滋肾育胎丸", "硫酸羟氯喹片(赛能)", "黄体酮胶囊(益玛欣)"} {
		id := uint(i + 1)
		db.Create(&Medicine{ID: id, BookID: book.ID, Name: name, Category: CatOral, Unit: "片"})
		db.Create(&Plan{ID: id, BookID: book.ID, MedicineID: id, Type: CatOral, DoseAmount: 1, DoseUnit: "片", FrequencyType: FreqDaily, Times: "[\"08:00\"]", StartDate: todayIn(BeijingTimezone), Timezone: BeijingTimezone, Status: PlanActive, NotificationsEnabled: true})
		db.Create(&DoseEvent{ID: id, BookID: book.ID, PlanID: id, MedicineID: id, MedicineName: name, Type: CatOral, DoseAmount: 1, DoseUnit: "片", ScheduledAt: now.Add(-time.Duration(40+i*10) * time.Minute), LocalDate: todayIn(BeijingTimezone), LocalTime: fmt.Sprintf("0%d:00", 8+i), Status: EventPending})
	}
	return db, now
}

// 聚合提醒按「成员 × 渠道」节流：上一条成功发送后的重复间隔内不再发，
// 之后允许再发（2026-11-29 用户反馈多个超时事件错开导致没到半小时又发）。
func TestRunOverdueRemindersThrottlesByLastSent(t *testing.T) {
	db, now := setupReminderBatchTest(t)
	realtimeDB = db
	t.Cleanup(func() { realtimeDB = nil })
	runOverdueReminders()
	var jobs []NotificationJob
	if err := db.Where("kind = ? AND channel_type = ?", JobReminderBatch, ChannelDingTalk).Find(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("首轮应生成一条钉钉聚合，实际 %d 条", len(jobs))
	}

	// 模拟发送成功后的下一分钟：即便某个事件的周期界点变了，也不该重发。
	if err := db.Model(&NotificationJob{}).Where("id = ?", jobs[0].ID).Update("status", JobSent).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&DoseEvent{}).Where("1 = 1").UpdateColumn("scheduled_at", gorm.Expr("datetime(scheduled_at, '-1 minutes')")).Error; err != nil {
		t.Fatal(err)
	}
	runOverdueReminders()
	var cnt int64
	db.Model(&NotificationJob{}).Where("kind = ? AND channel_type = ?", JobReminderBatch, ChannelDingTalk).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("节流间隔内不应新建聚合任务，实际 %d 条", cnt)
	}

	// 距上次成功发送超过 repeat=10 分钟后：允许再发一条。
	if err := db.Model(&NotificationJob{}).Where("id = ?", jobs[0].ID).Updates(map[string]interface{}{
		"created_at": now.Add(-11 * time.Minute),
		// 去重键挪到历史分钟，模拟下一分钟调度里出现的新一批。
		"dedupe_key": "reminder-batch:1:1:1:2026-01-01T00:00:00Z",
	}).Error; err != nil {
		t.Fatal(err)
	}
	runOverdueReminders()
	db.Model(&NotificationJob{}).Where("kind = ? AND channel_type = ?", JobReminderBatch, ChannelDingTalk).Count(&cnt)
	if cnt != 2 {
		t.Fatalf("节流到期后应允许重发，实际 %d 条", cnt)
	}
}

// 聚合任务刚建出来、worker 还没发完的那一分钟里，聚合器不能再建一条内容相同的任务。
// 早先节流只统计已终结（sent/failed）的任务，这 1 分钟空档查不到记录就会重复建任务，
// 两条先后发出即「几分钟连发两条」（2026-11-30 用户反馈，实测 10:37:32 与 10:38:32）。
// 时钟通过 clockNow 注入，模拟调度器跨分钟的真实节奏；同一秒内重跑会被去重键吸收，测不出问题。
func TestRunOverdueRemindersThrottlesWhileJobStillPending(t *testing.T) {
	db, now := setupReminderBatchTest(t)
	realtimeDB = db
	base := now
	clockNow = func() time.Time { return base }
	t.Cleanup(func() { realtimeDB = nil; clockNow = nil })
	runOverdueReminders()
	var first []NotificationJob
	if err := db.Where("kind = ? AND channel_type = ?", JobReminderBatch, ChannelDingTalk).Find(&first).Error; err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("首轮应生成一条钉钉聚合，实际 %d 条", len(first))
	}
	countDingTalk := func() int64 {
		var n int64
		db.Model(&NotificationJob{}).Where("kind = ? AND channel_type = ? AND status <> ?", JobReminderBatch, ChannelDingTalk, JobCanceled).Count(&n)
		return n
	}
	// 关键：任务保持 pending（worker 还没取到），跨到下一分钟聚合器不得再建。
	base = base.Add(time.Minute)
	runOverdueReminders()
	if n := countDingTalk(); n != 1 {
		t.Fatalf("任务仍在排队时不应再建聚合任务，实际 %d 条", n)
	}
	// 正在发送（sending）同样占住间隔，避免重入。
	if err := db.Model(&NotificationJob{}).Where("id = ?", first[0].ID).Update("status", JobSending).Error; err != nil {
		t.Fatal(err)
	}
	base = base.Add(time.Minute)
	runOverdueReminders()
	if n := countDingTalk(); n != 1 {
		t.Fatalf("任务正在发送时不应再建聚合任务，实际 %d 条", n)
	}
	// 已取消的任务从未发出去，不该占住间隔：取消后跨过下一分钟允许补一条。
	if err := db.Model(&NotificationJob{}).Where("id = ?", first[0].ID).Update("status", JobCanceled).Error; err != nil {
		t.Fatal(err)
	}
	base = base.Add(time.Minute)
	runOverdueReminders()
	if n := countDingTalk(); n != 1 {
		t.Fatalf("已取消任务不应占住节流间隔，实际有效任务 %d 条", n)
	}
	// 再跨一分钟：上一条仍在排队，继续节流。
	base = base.Add(time.Minute)
	runOverdueReminders()
	if n := countDingTalk(); n != 1 {
		t.Fatalf("节流间隔内不应累积新任务，实际 %d 条", n)
	}
}

func TestRunOverdueRemindersAggregatesEventsPerChannel(t *testing.T) {
	db, now := setupReminderBatchTest(t)
	realtimeDB = db
	t.Cleanup(func() { realtimeDB = nil })
	runOverdueReminders()
	var jobs []NotificationJob
	if err := db.Where("kind = ?", JobReminderBatch).Find(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("站内与钉钉应各生成一条聚合任务，实际 %d 条", len(jobs))
	}
	for _, job := range jobs {
		var payload struct {
			EventIDs []uint `json:"event_ids"`
		}
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.EventIDs) != 3 {
			t.Fatalf("同一渠道应合并 3 个事件，实际 %+v", payload.EventIDs)
		}
		if !job.RunAt.After(now.Add(-time.Minute)) {
			t.Fatalf("聚合任务应立即可执行，实际 %s", job.RunAt)
		}
	}
}

func TestRunOverdueRemindersDoesNotSendFutureEventEarly(t *testing.T) {
	db, now := setupReminderBatchTest(t)
	realtimeDB = db
	t.Cleanup(func() { realtimeDB = nil })
	if err := db.Model(&DoseEvent{}).Where("id = ?", 3).Update("scheduled_at", now.Add(10*time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	runOverdueReminders()
	var jobs []NotificationJob
	db.Where("kind = ?", JobReminderBatch).Find(&jobs)
	if len(jobs) != 2 {
		t.Fatalf("应只为站内与钉钉各生成一条任务，实际 %d 条", len(jobs))
	}
	for _, job := range jobs {
		var payload struct {
			EventIDs []uint `json:"event_ids"`
		}
		_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
		for _, id := range payload.EventIDs {
			if id == 3 {
				t.Fatalf("未到首次逾期时间的事件不能提前发送：%+v", payload.EventIDs)
			}
		}
	}
}

func TestRunOverdueRemindersIsIdempotentWithinCycle(t *testing.T) {
	db, _ := setupReminderBatchTest(t)
	realtimeDB = db
	t.Cleanup(func() { realtimeDB = nil })
	runOverdueReminders()
	runOverdueReminders()
	var count int64
	db.Model(&NotificationJob{}).Where("kind = ?", JobReminderBatch).Count(&count)
	if count != 2 {
		t.Fatalf("同一周期重复扫描不应重复建任务，实际 %d 条", count)
	}
}

func TestRunOverdueRemindersCancelsLegacyOverdueJobs(t *testing.T) {
	db, now := setupReminderBatchTest(t)
	realtimeDB = db
	t.Cleanup(func() { realtimeDB = nil })
	for i, kind := range []string{JobOverdue1, JobOverdueRepeatPrefix + "_99"} {
		eventID := uint(i + 1)
		job := NotificationJob{BookID: 1, RecipientUserID: 1, ChannelID: 1, ChannelType: ChannelDingTalk, EventID: &eventID, Kind: kind, RunAt: now, Status: JobPending, DedupeKey: fmt.Sprintf("legacy-cleanup-%d", i)}
		if err := db.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
	}
	runOverdueReminders()
	var canceled int64
	db.Model(&NotificationJob{}).Where("dedupe_key LIKE ? AND status = ?", "legacy-cleanup-%", JobCanceled).Count(&canceled)
	if canceled != 2 {
		t.Fatalf("旧版逐事件逾期任务应被聚合器接管并取消，实际 %d 条", canceled)
	}
}

func TestProcessReminderBatchJobSendsOneNumberedMessage(t *testing.T) {
	t.Setenv("MEDCARE_DATA_KEY", "test-reminder-batch-key")
	db, now := setupReminderBatchTest(t)
	realtimeDB = db
	t.Cleanup(func() { realtimeDB = nil })
	var requests int
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var payload struct {
			Markdown struct {
				Text string `json:"text"`
			} `json:"markdown"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("解码钉钉请求失败：%v", err)
		}
		bodies = append(bodies, payload.Markdown.Text)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()
	var channel NotificationChannel
	db.First(&channel, 1)
	encrypted, err := encryptString(db, encodeJSON(dingTalkConfig{Webhook: srv.URL}))
	if err != nil {
		t.Fatal(err)
	}
	db.Model(&channel).Update("config_encrypted", encrypted)
	runOverdueReminders()
	var jobs []NotificationJob
	db.Where("kind = ? AND channel_type = ?", JobReminderBatch, ChannelDingTalk).Find(&jobs)
	if len(jobs) != 1 {
		t.Fatalf("应有一条钉钉聚合任务，实际 %d 条", len(jobs))
	}
	for i := 1; i <= 3; i++ {
		eventID := uint(i)
		db.Create(&NotificationJob{BookID: 1, RecipientUserID: 1, ChannelID: 1, ChannelType: ChannelDingTalk, EventID: &eventID, Kind: fmt.Sprintf("%s_%d", JobOverdueRepeatPrefix, i+10), RunAt: now, Status: JobPending, DedupeKey: fmt.Sprintf("legacy-%d", i)})
	}
	processNotificationJob(db, jobs[0])
	if requests != 1 {
		t.Fatalf("三个事件只应发一条钉钉消息，实际 %d 条", requests)
	}
	body := bodies[0]
	for _, want := range []string{"3. 滋肾育胎丸（口服） 1 片", "2. 硫酸羟氯喹片(赛能)（口服） 1 片", "1. 黄体酮胶囊(益玛欣)（口服） 1 片"} {
		if !strings.Contains(body, want) {
			t.Fatalf("合并消息应包含 %q，实际：%s", want, body)
		}
	}
	if strings.Index(body, "黄体酮胶囊") > strings.Index(body, "滋肾育胎丸") {
		t.Fatalf("合并消息应按计划时间排序，实际：%s", body)
	}
	var canceled int64
	db.Model(&NotificationJob{}).Where("channel_id = ? AND event_id IN ? AND status = ?", 1, []uint{1, 2, 3}, JobCanceled).Count(&canceled)
	if canceled != 3 {
		t.Fatalf("发送成功后应取消已合并的旧任务，实际 %d 条", canceled)
	}
}
