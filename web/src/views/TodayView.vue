<template>
  <div class="page">
    <div class="page-head">
      <div>
        <div class="eyebrow">今日</div>
        <h1>{{ dateTitle }}</h1>
        <p>{{ weekdayLabel }} · {{ isToday ? '今天' : '当天' }}有 {{ dashboard?.summary?.total || 0 }} 项用药<template v-if="medSummary">：{{ medSummary }}</template></p>
      </div>
      <div class="head-actions">
        <button v-if="canRecord && backfillItems.length" class="btn btn-primary btn-sm" @click="openBackfill">
          <AppIcon name="check" :size="15" />补记 {{ backfillItems.length }} 项
        </button>
        <button class="icon-btn" aria-label="刷新" @click="load()"><AppIcon name="refresh" :size="20" /></button>
      </div>
    </div>

    <section class="card progress-card">
      <div class="ring" :style="{ '--pct': progress }" role="img" :aria-label="'今日完成进度 ' + progress + '%'"><div class="ring-inner">{{ progress }}%</div></div>
      <div class="progress-main">
        <div class="eyebrow">今日进度</div>
        <div class="progress-count">{{ dashboard?.summary?.done || 0 }} / {{ dashboard?.summary?.total || 0 }}</div>
        <div class="muted small">完成 {{ dashboard?.summary?.done || 0 }} 项 · 待完成 {{ dashboard?.summary?.pending || 0 }} 项</div>
        <div class="progress-track" style="margin-top:8px"><span :style="{ width: progress + '%' }" /></div>
      </div>
    </section>

    <div class="date-strip">
      <button v-for="d in dateStrip" :key="d.date" class="date-pill" :class="{ active: d.date === date, today: d.date === today }" @click="selectDate(d.date)">
        <span>{{ d.week }}</span>
        <b>{{ d.day }}</b>
      </button>
    </div>

    <div class="type-bar">
      <button v-for="t in typeFilters" :key="t.value" class="type-chip" :class="{ active: typeFilter === t.value }" @click="typeFilter = t.value">
        {{ t.label }}<b class="type-count">{{ typeCounts[t.value] || 0 }}</b>
      </button>
    </div>

    <div class="status-bar">
      <button v-for="s in statusFilters" :key="s.value" class="status-chip" :class="[s.value || 'all', { active: statusFilter === s.value }]" @click="statusFilter = s.value">
        <span>{{ s.label }}</span>
        <b>{{ statusCounts[s.value || 'all'] ?? 0 }}</b>
      </button>
    </div>

    <!-- 刷新时不要把整块内容换成「加载中…」：那样列表会被销毁重建，
         页面高度塌下去，浏览器的滚动位置直接归零——过去补记时每点一条
         就要重新滑回下面找下一条，就是这个原因。
         只有第一次进入（还没有数据）才显示加载提示。 -->
    <div v-if="loading && !dashboard" class="card muted">加载中…</div>
    <template v-if="!loading || dashboard">
      <section v-if="filteredOverdue.length" class="section">
        <div class="section-head"><h2 style="color:var(--mc-danger)">超时 {{ filteredOverdue.length }} 项</h2><span class="tiny muted">完成后可撤销</span></div>
        <div class="list">
          <article v-for="(ev, idx) in filteredOverdue" :key="ev.id" class="event-card overdue">
            <span class="event-index overdue">{{ idx + 1 }}</span>
            <div class="type-dot" :class="evCat(ev)"><AppIcon :name="typeIcon(evCat(ev))" :size="18" /></div>
            <div class="event-main">
              <div class="event-title-row"><MedicineNameLink as="span" class="event-title" :medicine-id="ev.medicine_id" :missing="!!ev.medicine_missing" :label="ev.medicine_name || '药品已删除'" /><span v-if="ev.medicine_missing" class="badge missed">药品已删除</span><span class="badge type-badge" :class="evCat(ev)">{{ categoryLabel(evCat(ev)) }}</span><span class="badge missed">{{ overdueLabel(ev) }}</span></div>
              <div class="event-dose-row">
                <span class="event-dose">{{ ev.dose_amount }} {{ ev.dose_unit }}</span>
                <span v-if="isDoseCorrected(ev)" class="badge corrected">已更正</span>
                <span class="event-time">{{ ev.local_time }}</span>
                <span v-if="stockText(ev)" class="event-stock" :class="{ empty: Number(ev.stock_quantity || 0) <= 0 }">{{ stockText(ev) }}</span>
                <button v-if="canStockIn && !ev.medicine_missing && ev.medicine_id" type="button" class="btn btn-ghost btn-xs event-stock-btn" @click.stop="openStockIn(ev)"><AppIcon name="download" :size="13" />入库</button>
                <span v-if="ev.location_name" class="event-plan">{{ ev.location_name }}</span>
                <span v-if="ev.executor_name" class="event-plan">{{ executorLabel(ev.executor_type) }} {{ ev.executor_name }}</span>
              </div>
              <div class="event-actions">
                <template v-if="canRecord">
                  <button class="btn btn-primary btn-sm" @click="complete(ev)">完成</button>
                  <button class="btn btn-outline btn-sm" @click="miss(ev)">漏服</button>
                </template>
                <button v-if="canRemind" class="btn btn-outline btn-sm" @click="remind(ev)">提醒用药</button>
                <button v-if="canRecord" class="btn btn-outline btn-sm" @click="openActions(ev)">更多</button>
              </div>
            </div>
          </article>
        </div>
      </section>

      <!-- 「下一项」是一张未完成的待办卡片，选了任何状态/分类筛选时都不该出现，
           否则筛「已完成」还会看到一条未完成的药，看着像筛选失效。 -->
      <section v-if="dashboard?.next_event && !typeFilter && !statusFilter" class="card next-card">
        <div class="next-main">
          <div class="eyebrow">下一项</div>
          <div class="next-title">{{ dashboard.next_event.local_time }} · <MedicineNameLink as="span" :medicine-id="dashboard.next_event.medicine_id" :missing="!!dashboard.next_event.medicine_missing" :label="dashboard.next_event.medicine_name" /><span class="badge type-badge" :class="evCat(dashboard.next_event)" style="margin-left:6px">{{ categoryLabel(evCat(dashboard.next_event)) }}</span></div>
          <div class="event-dose-row" style="margin-top:8px">
            <span class="event-dose">{{ dashboard.next_event.dose_amount }} {{ dashboard.next_event.dose_unit }}</span>
            <span v-if="stockText(dashboard.next_event)" class="event-stock" :class="{ empty: Number(dashboard.next_event.stock_quantity || 0) <= 0 }">{{ stockText(dashboard.next_event) }}</span>
            <button v-if="canStockIn && !dashboard.next_event.medicine_missing && dashboard.next_event.medicine_id" type="button" class="btn btn-ghost btn-xs event-stock-btn" @click.stop="openStockIn(dashboard.next_event)"><AppIcon name="download" :size="13" />入库</button>
            <span v-if="dashboard.next_event.location_name" class="event-plan">{{ dashboard.next_event.location_name }}</span>
            <span v-if="dashboard.next_event.executor_name" class="event-plan">{{ executorLabel(dashboard.next_event.executor_type) }} {{ dashboard.next_event.executor_name }}</span>
          </div>
        </div>
        <div class="next-actions">
          <button v-if="canRecord" class="btn btn-outline" @click="snooze(dashboard.next_event, 10)">稍后</button>
          <button v-if="canRecord" class="btn btn-primary" @click="complete(dashboard.next_event)">完成</button>
          <button v-else-if="canRemind" class="btn btn-primary" @click="remind(dashboard.next_event)">提醒用药</button>
        </div>
      </section>

      <section v-for="group in visibleGroups" :key="group.key" class="section">
        <div class="section-head"><h2>{{ group.label }}</h2><span class="tiny muted">{{ group.events.length }} 项</span></div>
        <div class="list">
          <article v-for="(ev, idx) in group.events" :key="ev.id" class="event-card" :class="{ done: eventStatus(ev) === 'done', overdue: eventStatus(ev) === 'overdue' }">
            <span class="event-index" :class="{ done: ev.status === 'done' }">{{ idx + 1 }}</span>
            <button class="check" :class="{ done: ev.status === 'done', locked: !canRecord, early: eventStatus(ev) === 'upcoming' }" :aria-label="ev.status === 'done' ? '撤销完成' : (eventStatus(ev) === 'upcoming' ? '提前标记完成' : '标记完成')" @click="onCheck(ev)">
              <AppIcon v-if="ev.status === 'done'" name="check" :size="22" />
              <AppIcon v-else name="check" :size="20" />
            </button>
            <div class="event-main" @click="openActions(ev)">
              <div class="event-title-row">
                <MedicineNameLink as="span" class="event-title" :medicine-id="ev.medicine_id" :missing="!!ev.medicine_missing" :label="ev.medicine_name || '药品已删除'" />
                <span v-if="ev.medicine_missing" class="badge missed">药品已删除</span>
                <span class="badge type-badge" :class="evCat(ev)">{{ categoryLabel(evCat(ev)) }}</span>
                <span class="badge" :class="statusClass(ev)">{{ statusLabel(ev) }}</span>
              </div>
              <div class="event-dose-row">
                <span class="event-dose">{{ ev.dose_amount }} {{ ev.dose_unit }}</span>
                <span v-if="isDoseCorrected(ev)" class="badge corrected">已更正</span>
                <span class="event-time">{{ ev.local_time }}</span>
                <span v-if="stockText(ev)" class="event-stock" :class="{ empty: Number(ev.stock_quantity || 0) <= 0 }">{{ stockText(ev) }}</span>
                <button v-if="canStockIn && !ev.medicine_missing && ev.medicine_id" type="button" class="btn btn-ghost btn-xs event-stock-btn" @click.stop="openStockIn(ev)"><AppIcon name="download" :size="13" />入库</button>
                <span v-if="ev.plan_title" class="event-plan">{{ ev.plan_title }}</span>
              </div>
              <div v-if="ev.location_name" class="event-meta location-line"><AppIcon name="location" :size="13" />{{ ev.location_name }}<span v-if="ev.address">· {{ ev.address }}</span></div>
              <div v-if="ev.executor_name" class="event-meta location-line"><AppIcon name="user" :size="13" />{{ executorLabel(ev.executor_type) }} {{ ev.executor_name }}</div>
              <div v-if="evCat(ev) === 'infusion' && infusionText(ev)" class="event-meta location-line"><AppIcon name="clock" :size="13" />{{ infusionText(ev) }}</div>
              <div v-if="evCat(ev) === 'infusion' && actualRange(ev)" class="event-meta location-line"><AppIcon name="clock" :size="13" />{{ actualRange(ev) }}</div>
              <div v-if="ev.medicine_missing" class="event-meta" style="color:var(--mc-danger)">关联药品已被删除，请到计划里改成现有药品，否则打卡会提示库存不足</div>
              <div v-if="canRecord && eventStatus(ev) === 'upcoming'" class="event-meta early-line">还没到点也可以提前完成，点左边的圆圈即可</div>
            </div>
            <div class="type-dot" :class="evCat(ev)"><AppIcon :name="typeIcon(evCat(ev))" :size="18" /></div>
          </article>
        </div>
      </section>

      <section v-if="hasTodayEvents && statusFilter && !filteredOverdue.length && !visibleGroups.length" class="card muted">该状态下暂无用药</section>
      <section v-if="hasTodayEvents && typeFilter && !filteredOverdue.length && !visibleGroups.length" class="card muted">该分类下暂无用药</section>

      <section v-if="!hasTodayEvents && (dashboard?.active_plan_count || 0) > 0" class="empty card">
        <div class="empty-icon"><AppIcon name="calendar" :size="30" /></div>
        <h3>{{ isToday ? '今天没有用药安排' : '当天没有用药安排' }}</h3>
        <p v-if="dashboard?.next_upcoming">下一项：{{ upcomingLabel }} · {{ dashboard.next_upcoming.medicine_name }}（{{ dashboard.next_upcoming.dose_amount }} {{ dashboard.next_upcoming.dose_unit }}）</p>
        <p v-else>已有进行中的计划，但这一天没有排到用药。</p>
        <div class="empty-actions">
          <router-link to="/plans" class="btn btn-outline">查看计划</router-link>
        </div>
      </section>

      <section v-if="!hasTodayEvents && !(dashboard?.active_plan_count || 0)" class="empty card">
        <div class="empty-icon"><AppIcon name="sparkles" :size="30" /></div>
        <h3>{{ isToday ? '今天还没有安排' : '当天还没有安排' }}</h3>
        <template v-if="canMedicine || canPlan">
          <p>拍一张处方单/治疗单让 AI 生成计划，或手动新建一个用药计划（需要「处方识别 · 识别」或「用药计划 · 新建」）。</p>
          <div class="empty-actions">
            <router-link v-if="canMedicine" to="/prescriptions" class="btn btn-primary">AI 识别处方</router-link>
            <router-link v-if="canPlan" to="/plans/new" class="btn btn-outline">新建计划</router-link>
          </div>
        </template>
        <p v-else>用药计划还没建好，请联系管理员或监护人添加；建好后你会在这里看到今天的安排。</p>
      </section>

      <section v-if="noPlanAlerts.length" class="section">
        <div class="section-head"><h2>用药计划提醒</h2><router-link to="/medicines" class="small" style="color:var(--mc-primary-strong);font-weight:700">去建计划</router-link></div>
        <div class="list">
          <div v-for="(m, i) in noPlanAlerts.slice(0, 3)" :key="m.id" class="card alert-row">
            <span class="row-index">{{ i + 1 }}</span><span class="badge warn">一周无计划</span>
            <div style="flex:1;min-width:0"><div style="font-weight:700">{{ m.name }}</div><div class="tiny muted">超过 7 天没有用药计划</div></div>
            <router-link :to="'/plans/new?medicine_id=' + m.id" class="small" style="color:var(--mc-primary-strong);font-weight:700">去建计划</router-link>
          </div>
        </div>
      </section>
      <section v-if="alerts.length" class="section">
        <div class="section-head"><h2>库存提醒</h2><router-link to="/medicines" class="small" style="color:var(--mc-primary-strong);font-weight:700">去补货</router-link></div>
        <div class="list">
          <div v-for="(m, i) in alerts.slice(0, 3)" :key="m.id" class="card alert-row">
            <span class="row-index">{{ i + 1 }}</span><span class="badge" :class="Number(m.stock_quantity) < 0 ? 'missed' : 'warn'">库存 {{ formatStockWithDebt(m.stock_quantity, m.unit) }}</span>
            <div style="flex:1;min-width:0"><div style="font-weight:700">{{ m.name }}</div><div class="tiny muted">{{ m.nearest_expiry ? '最近有效期 ' + m.nearest_expiry : '未设置有效期' }}</div></div>
            <AppIcon name="chevron" :size="16" />
          </div>
        </div>
      </section>
    </template>

    <Teleport to="body">
      <!-- 批量补记：把过去某天没点「完成」的用药一次补齐，省得一条条点、条条刷新 -->
      <div v-if="backfillOpen" class="sheet-backdrop">
        <section class="sheet" role="dialog" aria-modal="true">
          <div class="sheet-grab" />
          <div class="sheet-head">
            <div>
              <div class="eyebrow">{{ dateTitle }}</div>
              <h2>补记用药</h2>
            </div>
            <button class="icon-btn" aria-label="关闭" @click="backfillOpen = false"><AppIcon name="close" /></button>
          </div>
          <div class="sheet-body">
            <p class="tiny muted backfill-hint">
              这天有 {{ backfillItems.length }} 项还没点「完成」，是当时没来得及补上吗？勾选后一次补齐，库存照常扣减。
            </p>
            <div class="backfill-list">
              <button type="button" class="backfill-all" @click="toggleBackfillAll">
                <span class="backfill-box" :class="{ on: backfillAllChecked }" aria-hidden="true"><AppIcon v-if="backfillAllChecked" name="check" :size="13" /></span>
                <span class="backfill-all-text">{{ backfillAllChecked ? '取消全选' : '全选' }}</span>
                <span class="tiny muted">已选 {{ backfillSelected }} / {{ backfillItems.length }}</span>
              </button>
              <button
                v-for="ev in backfillItems"
                :key="ev.id"
                type="button"
                class="backfill-row"
                :class="{ on: backfillIds.includes(ev.id) }"
                @click="toggleBackfill(ev.id)"
              >
                <span class="backfill-box" :class="{ on: backfillIds.includes(ev.id) }" aria-hidden="true"><AppIcon v-if="backfillIds.includes(ev.id)" name="check" :size="13" /></span>
                <span class="backfill-row-main">
                  <span class="backfill-row-title">{{ ev.medicine_name || '药品已删除' }}</span>
                  <span class="backfill-row-sub">{{ ev.local_time }} · {{ ev.dose_amount }} {{ ev.dose_unit }}<template v-if="ev.plan_title"> · {{ ev.plan_title }}</template></span>
                </span>
                <span class="badge" :class="ev.status === 'missed' ? 'missed' : 'pending'">{{ ev.status === 'missed' ? '漏服' : '未完成' }}</span>
              </button>
            </div>
            <div class="sheet-foot">
              <button type="button" class="btn btn-outline btn-block" @click="backfillOpen = false">取消</button>
              <button class="btn btn-primary btn-block" :disabled="backfilling || !backfillSelected" @click="submitBackfill()">
                {{ backfilling ? '补记中…' : `补记 ${backfillSelected} 项` }}
              </button>
            </div>
          </div>
        </section>
      </div>

      <div v-if="actionEvent" class="sheet-backdrop">
        <section class="sheet" role="dialog" aria-modal="true">
          <div class="sheet-grab" />
          <div class="sheet-head"><div><div class="eyebrow">{{ actionEvent.local_time }}</div><h2>{{ actionEvent.medicine_name }}</h2></div><button class="icon-btn" aria-label="关闭" @click="actionEvent = null"><AppIcon name="close" /></button></div>
          <div class="sheet-body">
            <div class="event-meta" style="margin-bottom:14px"><span>{{ actionEvent.dose_amount }} {{ actionEvent.dose_unit }}</span><span v-if="isDoseCorrected(actionEvent)" class="badge corrected">已更正</span><span v-if="actionEvent.location_name">{{ actionEvent.location_name }}</span><span v-if="actionEvent.executor_name">{{ executorLabel(actionEvent.executor_type) }} {{ actionEvent.executor_name }}</span><span v-if="actionEvent.type === 'infusion' && infusionText(actionEvent)">{{ infusionText(actionEvent) }}</span><span v-if="actionEvent.type === 'infusion' && actualRange(actionEvent)">{{ actualRange(actionEvent) }}</span><span v-if="actionEvent.plan_title">{{ actionEvent.plan_title }}</span></div>
            <div class="list">
              <button v-if="canRecord && actionEvent.type === 'infusion' && actionEvent.status === 'pending' && !actionEvent.actual_start_at" class="btn btn-outline btn-block" @click="startInfusion(actionEvent)">开始输液（记录开始时间）</button>
              <button v-if="canRecord && (actionEvent.status === 'pending' || actionEvent.status === 'missed')" class="btn btn-primary btn-block" @click="complete(actionEvent)">标记完成</button>
              <button v-if="canRecord && (actionEvent.status === 'pending' || actionEvent.status === 'missed')" class="btn btn-outline btn-block" @click="miss(actionEvent)">标记漏服</button>
              <button v-if="canRecord && actionEvent.status === 'done'" class="btn btn-outline btn-block" @click="undo(actionEvent)">撤销完成</button>
              <button v-if="canRecord" class="btn btn-outline btn-block" @click="openAdjust(actionEvent)">医生调整 / 自己调整</button>
              <!-- 直接跳到计划编辑页：改用药时间/频率/剂量等，比在下班时间临时调整更彻底 -->
              <button v-if="book.canPlanEdit && actionEvent.plan_id" class="btn btn-outline btn-block" @click="editPlan(actionEvent)">修改计划（时间 / 频率 / 剂量）</button>
              <button v-if="canRecord && actionEvent.status === 'pending'" class="btn btn-outline btn-block" @click="snooze(actionEvent, 30)">稍后 30 分钟</button>
              <button v-if="canRemind && actionEvent.status !== 'done' && actionEvent.status !== 'skipped'" class="btn btn-outline btn-block" @click="remind(actionEvent)">提醒用药</button>
              <p v-if="!canRecord && !canRemind" class="tiny muted" style="margin:2px 0 0">你在这里只能查看。需要记录或催办，请让管理员在「用药本 → 成员与权限」里勾上「用药记录 · 点完成」或「点提醒」。</p>
              <button v-if="actionEvent.location_name" class="btn btn-outline btn-block" @click="copy(actionEvent.address || actionEvent.location_name)">复制地点</button>
            </div>
          </div>
        </section>
      </div>

      <div v-if="adjustEvent" class="sheet-backdrop">
        <section class="sheet" role="dialog" aria-modal="true">
          <div class="sheet-grab" />
          <div class="sheet-head"><div><div class="eyebrow">调整</div><h2>记录一次调整</h2></div><button class="icon-btn" aria-label="关闭" @click="adjustEvent = null"><AppIcon name="close" /></button></div>
          <form class="sheet-body" @submit.prevent="submitAdjust">
            <div class="field"><label>调整类型</label><div class="chip-row"><button type="button" class="chip" :class="{ active: adjustForm.type === 'doctor' }" @click="adjustForm.type = 'doctor'">医生调整</button><button type="button" class="chip" :class="{ active: adjustForm.type === 'self' }" @click="adjustForm.type = 'self'">自己调整</button></div></div>
            <div class="field"><label>影响范围</label><div class="chip-row"><button type="button" class="chip" :class="{ active: adjustForm.scope === 'event' }" @click="adjustForm.scope = 'event'">仅本次</button><button type="button" class="chip" :class="{ active: adjustForm.scope === 'from_now' }" @click="adjustForm.scope = 'from_now'">从这次起</button><button type="button" class="chip" :class="{ active: adjustForm.scope === 'pause' }" @click="adjustForm.scope = 'pause'">暂停计划</button><button type="button" class="chip" :class="{ active: adjustForm.scope === 'end' }" @click="adjustForm.scope = 'end'">结束计划</button></div></div>
            <div v-if="adjustForm.scope === 'from_now'" class="card" style="margin-bottom:12px">
              <div class="field-row"><div class="field"><label>每次剂量</label><input v-model.number="adjustForm.doseAmount" type="number" min="0.01" step="0.01" class="input" /></div><div class="field"><label>单位</label><input v-model="adjustForm.doseUnit" class="input" /></div></div>
              <div class="field"><label>每天时间（逗号分隔，24 小时制）</label><input v-model="adjustForm.times" class="input" placeholder="08:00, 20:00" /></div>
              <div class="field"><label>结束日期（可空）</label><DateField v-model="adjustForm.endDate" placeholder="长期" clearable /></div>
            </div>
            <div class="field"><label>原因 / 备注</label><textarea v-model="adjustForm.note" class="textarea" placeholder="例如：复诊后医生减量" /></div>
            <div class="field-row"><div class="field"><label>医生（医生调整可填）</label><input v-model="adjustForm.doctor" class="input" /></div><div class="field"><label>医院</label><input v-model="adjustForm.hospital" class="input" /></div></div>
            <div class="sheet-foot"><button type="button" class="btn btn-outline btn-block" @click="adjustEvent = null">取消</button><button class="btn btn-primary btn-block" :disabled="adjusting">{{ adjusting ? '保存中…' : '确认调整' }}</button></div>
          </form>
        </section>
      </div>
      <!-- 剂量更正历史出库：改了「从今往后」的剂量数量时弹同一个组件（REQ-MEDCARE-20261212-001）--> 
      <!-- 今日列表里的「入库」：在本页弹层填完直接入库，不跳到库存页。
           跳页会把这天的筛选和滚动位置一起丢掉，回来还得重新找这条药；
           原地保存 + 局部刷新（load 保持滚动位置）更顺手。 -->
      <div v-if="stockInEvent" class="sheet-backdrop">
        <section class="sheet" role="dialog" aria-modal="true">
          <div class="sheet-grab" />
          <div class="sheet-head">
            <div><div class="eyebrow">{{ stockInEvent.medicine_name || '药品入库' }}</div><h2>入库</h2></div>
            <button class="icon-btn" aria-label="关闭" @click="closeStockIn"><AppIcon name="close" /></button>
          </div>
          <form class="sheet-body" @submit.prevent="submitStockIn">
            <p class="tiny muted" style="margin:-2px 0 10px">
              {{ stockInEvent.medicine_name }} 当前库存 {{ stockInStockText }}。保存后回到今日列表，不用换页。
            </p>
            <StockInFields :model-value="stockInForm" :unit="stockInUnit" @update:model-value="(v) => Object.assign(stockInForm, v)" />
            <div class="sheet-foot">
              <button type="button" class="btn btn-outline btn-block" :disabled="stockInSaving" @click="closeStockIn">取消</button>
              <button class="btn btn-primary btn-block" :disabled="stockInSaving">{{ stockInSaving ? '入库中…' : '确认入库' }}</button>
            </div>
          </form>
        </section>
      </div>

      <DoseCorrectionDialog
        :open="doseFixOpen"
        :preview="doseFixPreview"
        :loading="doseFixLoading"
        :saving="adjusting"
        @close="doseFix.onClose"
        @scope-change="doseFix.onScopeChange"
        @keep-future="doseFix.onKeepFuture"
        @correct="doseFix.onCorrect"
      />
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import AppIcon from '../components/AppIcon.vue'
import DateField from '../components/DateField.vue'
import DoseCorrectionDialog from '../components/DoseCorrectionDialog.vue'
import MedicineNameLink from '../components/MedicineNameLink.vue'
import StockInFields from '../components/StockInFields.vue'
import { eventApi, medicineApi, planApi, type Dashboard, type DoseEvent, type DoseFixRecord, type Medicine } from '../api/medcare'
import { emptyStockInDraft, stockInQuantity, type StockInDraft } from '../utils/stock'
import { DOSE_FIX_PREVIEW_FAILED_TOAST, DOSE_FIX_REASON_TEXT, doseFixDoneToast, formatStockWithDebt, isDoseCorrected, useDoseFixFlow } from '../utils/doseFix'
import { useBookStore } from '../stores/book'
import { addDays, formatDateTime, localDate, weekdayLong, weekdayShort } from '../utils/date'
import { useUIStore } from '../stores/ui'
import { reportError } from '../utils/errors'

const book = useBookStore()
const ui = useUIStore()
const router = useRouter()
const dashboard = ref<Dashboard | null>(null)
const loading = ref(true)
const alerts = ref<Medicine[]>([])
const noPlanAlerts = ref<Medicine[]>([])
const date = ref(localDate())
const actionEvent = ref<DoseEvent | null>(null)
const adjustEvent = ref<DoseEvent | null>(null)
const adjustPlan = ref<any>(null)
// 能力判定与后端 requirePermission 同源：管理员可以逐人指定谁能点提醒、谁能点完成、
// 谁能管药品与计划。老人不识字时，通常由家人在自己的手机上代打卡。
const canRemind = computed(() => book.canRemind)
const canRecord = computed(() => book.canRecord)
const canMedicine = computed(() => book.canMedicineCreate || book.canPrescCreate)
const canStockIn = computed(() => book.canMedicineCreate && book.canMedicineView)
const canPlan = computed(() => book.canPlanCreate)
const noRecordHint = '管理员没有勾「用药记录 · 点完成」，可在「成员与权限」里勾上，或点「提醒用药」催家人'
const adjusting = ref(false)
const today = localDate()
const adjustForm = reactive({ type: 'doctor', scope: 'event', doseAmount: 1, doseUnit: '片', times: '08:00', endDate: '', note: '', doctor: '', hospital: '' })
// 「调整 → 从今往后」改了剂量时，历史出库要不要一起更正由同一个弹窗决定（REQ-MEDCARE-20261212-001）。
// 口径与计划编辑页完全一致：记住旧的数量 + 单位 + 药品，三种变化都先 preview，
// 后端分别回 unit_changed / medicine_changed / dose_unchanged，前端只在 prompt_required 时弹窗。
const adjustOrigDose = { amount: 0, unit: '', medicineId: 0 }
const doseFix = useDoseFixFlow({
  bookId: () => book.currentId,
  planId: () => Number(adjustEvent.value?.plan_id || 0),
  dose: () => ({ amount: Number(adjustForm.doseAmount), unit: String(adjustForm.doseUnit || ''), medicineId: Number(adjustPlan.value?.medicine_id || 0) }),
  toast: (message, type, durationMs) => ui.showToast(message, type, durationMs),
})
const { open: doseFixOpen, preview: doseFixPreview, loading: doseFixLoading } = doseFix
let loadingSeq = 0
// 今日用药状态：未到时 / 进行中 / 超时 / 已完成 / 已跳过 / 漏服。
const GRACE_MS = 15 * 60 * 1000
const nowTs = ref(Date.now())
let clockTimer: number | null = null
const statusFilter = ref('')
const statusFilters = [
  { value: '', label: '全部' },
  { value: 'upcoming', label: '未到时' },
  { value: 'due', label: '进行中' },
  { value: 'overdue', label: '超时' },
  { value: 'done', label: '已完成' },
  { value: 'skipped', label: '已跳过' },
  { value: 'missed', label: '漏服' },
]

// ---------- 补记（过去某天一次性把没点「完成」的用药补齐） ----------
// 场景：某天临时有事没来得及点「完成」，事后翻到那一天补记。
// 过去一天一条条点很折磨：点一次刷新一次、页面还跳回顶部，得重新滑下来找下一条。
const backfillOpen = ref(false)
const backfillIds = ref<number[]>([])
const backfilling = ref(false)

// 补记候选：翻到的不是今天时，当天还没点「完成」的用药（仍待完成或已判漏服）。
const backfillItems = computed(() => {
  if (isToday.value) return []
  return allEvents.value.filter((ev) => ev.status === 'pending' || ev.status === 'missed')
})
const backfillSelected = computed(() => backfillIds.value.length)
const backfillAllChecked = computed(() => backfillItems.value.length > 0 && backfillSelected.value === backfillItems.value.length)

function openBackfill() {
  // 默认全选：绝大多数情况就是「这天该吃的都吃了」。
  backfillIds.value = backfillItems.value.map((ev) => ev.id)
  backfillOpen.value = true
}
function toggleBackfill(id: number) {
  const i = backfillIds.value.indexOf(id)
  if (i >= 0) backfillIds.value.splice(i, 1)
  else backfillIds.value.push(id)
}
function toggleBackfillAll() {
  backfillIds.value = backfillAllChecked.value ? [] : backfillItems.value.map((ev) => ev.id)
}

/**
 * 批量补记：一次请求交给服务端逐条处理，前端只刷新一次。
 * 失败分两类：库存不足/仅剩过期批次可以「仍要补记」，其余（如状态不允许）只提示不重试。
 */
async function submitBackfill(allowShortage = false) {
  if (!book.currentId || backfilling.value) return
  const ids = backfillIds.value.slice()
  if (!ids.length) return
  backfilling.value = true
  try {
    const res = await eventApi.batchComplete(book.currentId, ids, { deduct_stock: true, allow_shortage: allowShortage })
    const data = res.data?.data || {}
    const failed: any[] = (data.results || []).filter((r: any) => !r.ok)
    const completed = Number(data.completed || 0)
    // 库存类失败可以带着「仍要补记」再试一次（服务端会按现有库存扣减并记缺口）。
    const stockIssues = failed.filter((r: any) => r.code === 2002 || r.code === 2003)
    if (stockIssues.length && !allowShortage) {
      backfilling.value = false
      const ok = await ui.confirm({
        title: '库存不足',
        message: `${stockIssues.length} 项库存不足或仅剩过期批次，是否仍要补记？会按现有库存扣减并记录缺口。`,
        confirmText: '仍要补记',
      })
      if (ok) await submitBackfill(true)
      else await load()
      return
    }
    if (completed > 0 && !failed.length) ui.showToast(`已补记 ${completed} 项`)
    else if (completed > 0) ui.showToast(`已补记 ${completed} 项，${failed.length} 项未成功`)
    else ui.showToast(failed[0]?.message || '补记失败', 'error')
    backfillOpen.value = false
    backfillIds.value = []
    await load()
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '补记失败', 'error')
  } finally {
    backfilling.value = false
  }
}
function eventTs(ev: DoseEvent): number {
  const t = Date.parse(ev.scheduled_at || '')
  if (!Number.isNaN(t)) return t
  const d = (ev as any).local_date || ''
  const tm = (ev as any).local_time || '00:00'
  return Date.parse(d + 'T' + tm + ':00+08:00')
}

// ---------- 滚动位置保持 ----------
// 打卡 / 补记之后要重新拉一遍数据（库存、完成数都会变），但页面不该跳。
// 刷新前记住 window.scrollY，回来后还原；期间页面高度塌过一下也没关系，
// 还原用的是绝对像素位置，不是相对视口。
function scrollY(): number {
  return typeof window === 'undefined' ? 0 : window.scrollY || window.pageYOffset || 0
}
function restoreScroll(y: number): void {
  if (typeof window === 'undefined' || !y) return
  // 等一帧再还原：DOM 更新完、页面高度恢复后位置才是有效的。
  window.requestAnimationFrame(() => {
    window.requestAnimationFrame(() => {
      window.scrollTo({ top: y, behavior: 'auto' })
    })
  })
}
function eventStatus(ev: DoseEvent): string {
  if (ev.status === 'done') return 'done'
  if (ev.status === 'skipped') return 'skipped'
  if (ev.status === 'missed') return 'missed'
  const at = eventTs(ev)
  if (!at) return 'upcoming'
  const diff = nowTs.value - at
  if (diff < 0) return 'upcoming'
  if (diff < GRACE_MS) return 'due'
  return 'overdue'
}

const dateTitle = computed(() => {
  const [y, m, d] = date.value.split('-')
  return `${Number(m)}月${Number(d)}日`
})
const weekdayLabel = computed(() => weekdayLong(date.value))
const isToday = computed(() => date.value === localDate())
const progress = computed(() => {
  const total = dashboard.value?.summary?.total || 0
  const done = dashboard.value?.summary?.done || 0
  return total ? Math.round((done / total) * 100) : 0
})
// 首屏摘要：今天要用的药按时间取前 3 项，一打开就知道今天吃什么。
const medSummary = computed(() => {
  const list = [...allEvents.value].sort((a, b) => String(a.local_time || '').localeCompare(String(b.local_time || '')))
  const head = list.slice(0, 3).map((ev) => (ev.local_time ? ev.local_time + ' ' : '') + ev.medicine_name)
  if (!head.length) return ''
  return head.join('、') + (list.length > 3 ? ' 等 ' + list.length + ' 项' : '')
})

const allEvents = computed<DoseEvent[]>(() => {
  const seen = new Set<number>()
  const out: DoseEvent[] = []
  const push = (ev: DoseEvent) => { if (ev && !seen.has(ev.id)) { seen.add(ev.id); out.push(ev) } }
  ;(dashboard.value?.overdue || []).forEach(push)
  ;(dashboard.value?.groups || []).forEach((g) => (g.events || []).forEach(push))
  return out
})
// 药品分类筛选：口服 / 注射 / 输液 / 外用 / 其他
const typeFilter = ref('')
const typeFilters = [
  { value: '', label: '全部' },
  { value: 'oral', label: '口服' },
  { value: 'injection', label: '注射' },
  { value: 'infusion', label: '输液' },
  { value: 'topical', label: '外用' },
  { value: 'other', label: '其他' },
]
function matchesType(ev: DoseEvent) { return !typeFilter.value || evCat(ev) === typeFilter.value }
const typedEvents = computed(() => allEvents.value.filter(matchesType))
// 分类数量：按当前状态筛选统计各类有多少项，与下面的状态数量互相联动。
const typeCounts = computed<Record<string, number>>(() => {
  const c: Record<string, number> = { '': 0, oral: 0, injection: 0, infusion: 0, topical: 0, other: 0 }
  for (const ev of allEvents.value) {
    if (statusFilter.value && eventStatus(ev) !== statusFilter.value) continue
    c[''] = (c[''] || 0) + 1
    const t = evCat(ev)
    c[t] = (c[t] || 0) + 1
  }
  return c
})
const statusCounts = computed<Record<string, number>>(() => {
  const c: Record<string, number> = { all: typedEvents.value.length, upcoming: 0, due: 0, overdue: 0, done: 0, skipped: 0, missed: 0 }
  for (const ev of typedEvents.value) { const s = eventStatus(ev); c[s] = (c[s] || 0) + 1 }
  return c
})
function matchesStatus(ev: DoseEvent) { return !statusFilter.value || eventStatus(ev) === statusFilter.value }
// 超时的单独置顶展示，时间分组里不再重复。
const overdueIds = computed(() => new Set(allEvents.value.filter((ev) => eventStatus(ev) === 'overdue').map((ev) => ev.id)))
const visibleGroups = computed(() => (dashboard.value?.groups || [])
  .map((g) => ({ ...g, events: (g.events || []).filter((ev) => !overdueIds.value.has(ev.id)).filter(matchesType).filter(matchesStatus) }))
  .filter((g) => g.events.length))
const hasTodayEvents = computed(() => (dashboard.value?.summary?.total || 0) > 0)
const upcomingLabel = computed(() => {
  const ev = dashboard.value?.next_upcoming
  if (!ev) return ''
  const day = ev.local_date === localDate() ? '今天' : ev.local_date.slice(5).replace('-', '月') + '日'
  return day + ' ' + ev.local_time
})
const filteredOverdue = computed(() => allEvents.value.filter((ev) => eventStatus(ev) === 'overdue').filter(matchesType).filter(matchesStatus))
const dateStrip = computed(() => {
  const out = []
  for (let i = -3; i <= 3; i++) {
    const day = addDays(date.value, i)
    out.push({ date: day, week: weekdayShort(day), day: Number(day.slice(8)) })
  }
  return out
})

// 药品分类中文名：与筛选条、药品页保持一致。
// 分类口径：药品档案分类优先，兼容旧数据回退计划给药途径（AI 建计划常把注射药填成 oral）。
function evCat(x: { medicine_category?: string; type?: string }) { return x.medicine_category || x.type || 'other' }
function categoryLabel(type?: string) {
  switch (type) {
    case 'oral': return '口服'
    case 'injection': return '注射'
    case 'infusion': return '输液'
    case 'topical': return '外用'
    default: return '其他'
  }
}
function typeIcon(type: string) { return type === 'injection' ? 'pill' : type === 'infusion' ? 'location' : 'pill' }
function executorLabel(type?: string) { return type === 'self' ? '自己' : type === 'family' ? '家人' : type === 'nurse' ? '护士' : type === 'doctor' ? '医生' : type === 'other' ? '他人' : '执行人' }
function hm(iso?: string) { if (!iso) return ''; try { return new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'Asia/Shanghai' }).format(new Date(iso)) } catch { return '' } }
function actualRange(ev: any) {
  const s = hm(ev?.actual_start_at); const e = hm(ev?.actual_end_at)
  if (!s && !e) return ''
  let text = '实际 '
  if (s) text += s + ' 开始'
  if (e) text += (s ? ' · ' : '') + e + ' 结束'
  if (s && e) { const mins = Math.round((new Date(ev.actual_end_at).getTime() - new Date(ev.actual_start_at).getTime()) / 60000); if (mins > 0) text += '（' + mins + ' 分钟）' }
  return text
}
async function startInfusion(ev: DoseEvent) {
  if (!book.currentId) return
  try { await eventApi.start(book.currentId, ev.id); ui.showToast('已记录开始时间'); actionEvent.value = null; await load() } catch (e: any) { ui.showToast(e?.response?.data?.message || '记录失败', 'error') }
}
function infusionText(ev: any) { const parts: string[] = []; if (ev?.drip_rate > 0) parts.push('滴速 ' + ev.drip_rate + ' 滴/分'); if (ev?.duration_minutes > 0) parts.push('预计 ' + ev.duration_minutes + ' 分钟'); return parts.join(' · ') }
function formatStock(value?: number): string {
  const n = Number(value || 0)
  if (!Number.isFinite(n)) return '0'
  return Number.isInteger(n) ? String(n) : String(Math.round(n * 100) / 100)
}
function stockText(ev: DoseEvent): string {
  if (ev.medicine_missing || !ev.stock_unit) return ''
  // 欠药（剂量更正允许把库存扣成负数）读成「库存欠 X」，不写裸负号
  const n = Number(ev.stock_quantity || 0)
  if (n < 0) return '库存' + formatStockWithDebt(n, ev.stock_unit)
  return '库存 ' + formatStock(n) + ' ' + ev.stock_unit
}
// ---------- 今日页原地入库 ----------
// 以前点「入库」是 router.push 跳到库存页，填完再回来：这天的日期选择、
// 状态/分类筛选和滚动位置全丢了，急着补库存的人每次都得重新翻回那条药。
// 现在把库存页同一套入库表单（StockInFields + 同一份草稿默认值）搬到今日页
// 弹层里：保存成功只重拉今日数据，人不离开这一屏。
const stockInEvent = ref<DoseEvent | null>(null)
const stockInSaving = ref(false)
const stockInForm = reactive<StockInDraft>(emptyStockInDraft())
const stockInUnit = computed(() => stockInEvent.value?.stock_unit || '')
// 弹层里先报当前库存，让人知道该补多少；欠药（负库存）读成「欠 X」，不写裸负号。
const stockInStockText = computed(() => {
  const ev = stockInEvent.value
  if (!ev || ev.medicine_missing || !ev.stock_unit) return '未知'
  const n = Number(ev.stock_quantity || 0)
  if (n < 0) return formatStockWithDebt(n, ev.stock_unit)
  return formatStock(n) + ' ' + ev.stock_unit
})
function openStockIn(ev: DoseEvent) {
  if (!ev.medicine_id || ev.medicine_missing) return
  Object.assign(stockInForm, emptyStockInDraft())
  stockInEvent.value = ev
}
function closeStockIn() {
  if (!stockInSaving.value) stockInEvent.value = null
}
async function submitStockIn() {
  const ev = stockInEvent.value
  if (!ev?.medicine_id || !book.currentId || stockInSaving.value) return
  const qty = stockInQuantity(stockInForm)
  if (!(qty > 0)) { ui.showToast('请填写入库数量，或填包装数与每包装含量', 'error'); return }
  stockInSaving.value = true
  try {
    await medicineApi.stockIn(book.currentId, ev.medicine_id, { ...stockInForm, quantity: qty })
    const unit = ev.stock_unit || ''
    ui.showToast(`已入库 ${qty}${unit ? ' ' + unit : ''}`)
    stockInEvent.value = null
    Object.assign(stockInForm, emptyStockInDraft())
    // 局部刷新：keepScroll 默认为真，列表不重建、滚动位置不动，
    // 只有这条药的库存数字和下面的库存提醒会变。
    await load()
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '入库失败', 'error')
  } finally {
    stockInSaving.value = false
  }
}
function statusClass(ev: DoseEvent) {
  const s = eventStatus(ev)
  if (s === 'done') return 'done'
  if (s === 'missed' || s === 'overdue') return 'missed'
  if (s === 'due') return 'doctor'
  if (s === 'skipped') return ev.skip_reason === 'doctor_adjusted' ? 'doctor' : 'self'
  return 'pending'
}
function overdueLabel(ev: DoseEvent) {
  if (ev.overdue_minutes < 1) return '刚到时间'
  if (ev.overdue_minutes < 60) return '逾期 ' + ev.overdue_minutes + ' 分钟'
  const hours = Math.floor(ev.overdue_minutes / 60)
  const mins = ev.overdue_minutes % 60
  return '逾期 ' + hours + ' 小时' + (mins ? ' ' + mins + ' 分钟' : '')
}
function statusLabel(ev: DoseEvent) {
  const s = eventStatus(ev)
  if (s === 'done') return ev.was_missed ? '补记完成' : '已完成'
  if (s === 'missed') return '漏服'
  if (s === 'skipped') return ev.skip_reason === 'doctor_adjusted' ? '医生调整' : ev.skip_reason === 'self_adjusted' ? '自己调整' : '已跳过'
  if (s === 'upcoming') return '未到时'
  if (s === 'due') return '进行中'
  return '超时'
}
// 换日期：内容整套换掉，回到顶部，不用保留上一页的滚动位置。
function selectDate(d: string) { date.value = d; load({ keepScroll: false }) }
/**
 * 拉取某一天的安排。
 * keepScroll 默认 true：打卡、补记这类「原地更新」要保持滚动位置，
 * 页面不能跳回顶部（否则每点一条就得重新滑回去找下一条）。
 * 换日期、换用药本时传 false，内容整套换掉了就该回到顶部。
 */
async function load(opts: { keepScroll?: boolean } = {}) {
  if (!book.currentId) return
  const seq = ++loadingSeq
  // 刷新前记下滚动位置，回来后还原：打卡、补记之后页面不要跳回顶部，
  // 否则用户刚点完一条就得重新滑回原处找下一条。
  const keep = opts.keepScroll === false ? 0 : scrollY()
  loading.value = true
  try {
    // 库存提醒属于「药品与库存 · 查看」，没有这一格时不请求，今日页照常能看。
    const [dash, alertRes] = await Promise.all([
      eventApi.dashboard(book.currentId, date.value),
      book.canMedicineView ? medicineApi.alerts(book.currentId) : Promise.resolve(null),
    ])
    if (seq !== loadingSeq) return
    dashboard.value = dash.data?.data || null
    const a = alertRes?.data?.data || {}
    alerts.value = [...(a.low_stock || []), ...(a.expiring || []), ...(a.expired || [])]
      noPlanAlerts.value = a.no_plan_week || []
    if (keep) restoreScroll(keep)
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '读取今日安排失败', 'error')
  } finally { if (seq === loadingSeq) loading.value = false }
}
/** 列表里的圆形勾选：没有「点击完成」权限时不静默失败，直接说明该找谁。 */
function onCheck(ev: DoseEvent) {
  if (!canRecord.value) {
    ui.showToast(noRecordHint, 'error')
    return
  }
  if (ev.status === 'done') undo(ev)
  else complete(ev)
}
async function complete(ev: DoseEvent) {
  if (!book.currentId) return
  // 药品已被删除：完成会因库存 0 报错，先引导去计划页改药品。
  if (ev.medicine_missing) {
    ui.showToast('这条记录的药品已被删除，请到计划页把药品改成现有的药品后再打卡', 'error')
    actionEvent.value = null
    return
  }
  actionEvent.value = null
  try {
    const res = await eventApi.complete(book.currentId, ev.id, { version: ev.version, deduct_stock: true })
    ui.showToast('已完成')
    await load()
  } catch (e: any) {
    const code = e?.response?.data?.code
    if (code === 2002) {
      const ok = await ui.confirm({ title: '库存不足', message: '库存不足，是否仍标记完成？会按现有库存扣减并记录缺口。', confirmText: '仍完成' })
      if (ok) {
        try { await eventApi.complete(book.currentId, ev.id, { version: ev.version, deduct_stock: true, allow_shortage: true }); ui.showToast('已完成'); await load() } catch (err: any) { ui.showToast(err?.response?.data?.message || '操作失败', 'error') }
      }
      return
    }
    if (code === 2003) {
      const ok = await ui.confirm({ title: '药品已过期', message: '当前只剩过期批次。建议不要使用。是否仅标记完成、不扣库存？', confirmText: '仍标记' })
      if (ok) {
        try { await eventApi.complete(book.currentId, ev.id, { version: ev.version, deduct_stock: false }); ui.showToast('已标记完成'); await load() } catch (err: any) { ui.showToast(err?.response?.data?.message || '操作失败', 'error') }
      }
      return
    }
    ui.showToast(e?.response?.data?.message || '完成失败', 'error')
  }
}
async function undo(ev: DoseEvent) {
  if (!book.currentId) return
  try { await eventApi.undo(book.currentId, ev.id); ui.showToast('已撤销'); await load() } catch (e: any) { ui.showToast(e?.response?.data?.message || '撤销失败', 'error') }
}
async function miss(ev: DoseEvent) {
  if (!book.currentId) return
  actionEvent.value = null
  const ok = await ui.confirm({ title: '标记漏服？', message: '标记后会取消该事件的提醒，之后仍可补记完成。', confirmText: '标记漏服' })
  if (!ok) return
  try { await eventApi.miss(book.currentId, ev.id, {}); ui.showToast('已标记漏服'); await load() } catch (e: any) { ui.showToast(e?.response?.data?.message || '操作失败', 'error') }
}
async function remind(ev: DoseEvent) {
  if (!book.currentId) return
  try {
    const res = await eventApi.remind(book.currentId, ev.id)
    const count = res.data?.data?.reminded || 0
    ui.showToast('已提醒 ' + count + ' 位用药人/监护人')
  } catch (e: any) { ui.showToast(e?.response?.data?.message || '提醒失败', 'error') }
}
async function snooze(ev: DoseEvent, minutes: number) {
  if (!book.currentId) return
  actionEvent.value = null
  try { await eventApi.snooze(book.currentId, ev.id, minutes); ui.showToast(`已稍后 ${minutes} 分钟`); await load() } catch (e: any) { ui.showToast(e?.response?.data?.message || '稍后提醒失败', 'error') }
}
function openActions(ev: DoseEvent) { actionEvent.value = ev }
// 跳到计划编辑页；改完计划后事件会按新时间重铺（未完成的更新、已完成的保留）。
function editPlan(ev: DoseEvent) {
  if (!ev.plan_id) return
  actionEvent.value = null
  router.push('/plans/' + ev.plan_id)
}
async function openAdjust(ev: DoseEvent) {
  actionEvent.value = null
  adjustEvent.value = ev
  adjustForm.note = ''
  adjustForm.doctor = ''
  adjustForm.hospital = ''
  adjustForm.scope = 'event'
  adjustForm.type = 'doctor'
  try {
    const res = await planApi.get(book.currentId!, ev.plan_id)
    adjustPlan.value = res.data?.data?.plan
    adjustForm.doseAmount = adjustPlan.value?.dose_amount || ev.dose_amount
    adjustForm.doseUnit = adjustPlan.value?.dose_unit || ev.dose_unit
    adjustForm.times = (adjustPlan.value?.frequency?.times || [ev.local_time]).join(', ')
    adjustForm.endDate = adjustPlan.value?.end_date || ''
    // 旧剂量以计划为准：判断这次算不算「改了数量 / 单位 / 药品」
    adjustOrigDose.amount = Number(adjustPlan.value?.dose_amount || 0)
    adjustOrigDose.unit = String(adjustPlan.value?.dose_unit || '')
    adjustOrigDose.medicineId = Number(adjustPlan.value?.medicine_id || 0)
  } catch (e) { reportError(e, '读取计划详情失败') }
}
async function submitAdjust() {
  if (!book.currentId || !adjustEvent.value) return
  if (adjustForm.type === 'doctor' && !adjustForm.note.trim()) { ui.showToast('请填写医生调整原因', 'error'); return }
  const changes: any = adjustForm.scope === 'from_now' ? {
    medicine_id: adjustPlan.value?.medicine_id || adjustEvent.value.medicine_id,
    title: adjustPlan.value?.title || adjustEvent.value.plan_title,
    type: adjustPlan.value?.type || adjustEvent.value.type,
    dose_amount: Number(adjustForm.doseAmount),
    dose_unit: adjustForm.doseUnit,
    frequency: { type: 'daily', times: adjustForm.times.split(',').map((s) => s.trim()).filter(Boolean) },
    start_date: adjustPlan.value?.start_date || today,
    end_date: adjustForm.endDate || '',
    timezone: adjustPlan.value?.timezone || book.current?.timezone || 'Asia/Shanghai',
    doctor: adjustForm.doctor,
    hospital: adjustForm.hospital,
    notes: adjustForm.note,
  } : undefined
  if (adjustForm.scope === 'from_now' && (!changes.dose_amount || !changes.dose_unit || !changes.frequency.times.length)) {
    ui.showToast('请填写剂量和至少一个时间', 'error'); return
  }
  // 从今往后改了剂量（数量 / 单位 / 药品）→ 先按事件所属计划预览历史影响，再决定怎么提交
  let doseCorrection: Record<string, any> | null = null
  let doseReason = ''
  const doseChanged = Number(adjustForm.doseAmount) !== Number(adjustOrigDose.amount) || String(adjustForm.doseUnit || '') !== String(adjustOrigDose.unit || '')
  // 调整弹层不能换药；只有真的读到过旧药品时才比较（旧值 0 说明计划详情没取到，别误判成换药）
  const medicineChanged = Number(adjustOrigDose.medicineId) > 0 && Number(adjustPlan.value?.medicine_id || 0) !== Number(adjustOrigDose.medicineId)
  if (adjustForm.scope === 'from_now' && (doseChanged || medicineChanged)) {
    const ask = await doseFix.ask()
    // 关窗＝取消这次调整：不发 adjust，保留调整弹层与已填内容
    if (ask.decision === 'abort') return
    doseCorrection = ask.payload
    doseReason = ask.reason
  }
  adjusting.value = true
  try {
    const res = await eventApi.adjust(book.currentId, adjustEvent.value.id, {
      version: adjustEvent.value.version,
      adjustment_type: adjustForm.type,
      scope: adjustForm.scope,
      changes,
      ...(doseCorrection ? { dose_correction: doseCorrection } : {}),
      note: adjustForm.note,
      doctor_name: adjustForm.doctor,
      hospital: adjustForm.hospital,
    })
    const fix = (res.data?.data?.dose_fix || null) as DoseFixRecord | null
    const warn = String(res.data?.data?.dose_fix_warning || '')
    // 提示优先级：真更正了 > 服务端拒绝原因 > 后端不弹窗的原因 > 普通调整
    const reasonText = DOSE_FIX_REASON_TEXT[doseReason] || ''
    if (fix) ui.showToast(doseFixDoneToast(fix, '调整已记录'), 'info', 6000)
    else if (warn) ui.showToast(warn, 'info', 6000)
    else if (doseReason === 'preview_failed') ui.showToast('调整已记录；' + DOSE_FIX_PREVIEW_FAILED_TOAST, 'info', 6000)
    else if (reasonText) ui.showToast('调整已记录；' + reasonText, 'info', 6000)
    else ui.showToast('调整已记录')
    adjustEvent.value = null
    await load()
  } catch (e: any) { ui.showToast(e?.response?.data?.message || '调整失败', 'error') }
  finally { doseFix.close(); adjusting.value = false }
}
async function copy(text: string) { try { await navigator.clipboard.writeText(text); ui.showToast('已复制') } catch { ui.showToast('复制失败', 'error') } }
onMounted(() => {
  load()
  // 每分钟刷新一次「未到时/进行中/超时」的判定。
  clockTimer = window.setInterval(() => { nowTs.value = Date.now() }, 30000)
})
onUnmounted(() => { if (clockTimer) window.clearInterval(clockTimer) })
// 换用药本：内容整套换掉，回到顶部。
watch(() => book.currentId, () => load({ keepScroll: false }))
</script>

<style scoped>
.date-strip { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: 6px; padding: 2px 0 8px; }
.date-strip::-webkit-scrollbar { display: none; }
.date-pill { width: 100%; aspect-ratio: 1 / 1; min-height: 0; border-radius: 12px; border: 1px solid var(--mc-border); background: var(--mc-surface); color: var(--mc-text-muted); display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 1px; }
.date-pill span { font-size: 10px; font-weight: 650; }
.date-pill b { font-size: 16px; color: var(--mc-text); }
.date-pill.active { background: var(--mc-primary); border-color: var(--mc-primary); }
.date-pill.active span, .date-pill.active b { color: #fff; }
.date-pill.today:not(.active) { border-color: var(--mc-primary); }
.progress-card { margin-top: 12px; display: flex; gap: 12px; align-items: center; }
.progress-main { flex: 1; min-width: 0; }
.progress-count { font-size: 19px; font-weight: 800; margin-top: 1px; }
.next-card { margin-top: 10px; display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; background: linear-gradient(135deg, var(--mc-primary-soft), var(--mc-surface)); }
.next-main { min-width: 0; flex: 1 1 140px; }
.next-title { font-size: 16px; font-weight: 800; margin-top: 2px; line-height: 1.3; overflow-wrap: anywhere; }
.next-actions { display: flex; gap: 6px; flex: 1 1 auto; justify-content: flex-end; flex-wrap: wrap; }
.next-actions .btn { white-space: nowrap; }
.empty-actions { display: flex; gap: 8px; justify-content: center; margin-top: 12px; flex-wrap: wrap; }
.alert-row { padding: 10px 12px; display: flex; align-items: center; gap: 8px; }
.location-line { color: var(--mc-primary-strong); align-items: center; }
@media (min-width: 900px) {
  .date-strip { display: flex; gap: 8px; padding-bottom: 10px; }
  /* 桌面也保持正方形：固定 48×48，别让旧的 min-height 把它拉高。 */
  .date-pill { flex: 0 0 48px; width: 48px; aspect-ratio: 1 / 1; min-height: 0; border-radius: 13px; }
  .date-pill span { font-size: 10px; }
  .date-pill b { font-size: 17px; }
  .progress-card { margin-top: 18px; gap: 16px; }
  .progress-count { font-size: 22px; }
  .next-card { margin-top: 12px; }
  .next-title { font-size: 18px; }
  .next-actions { gap: 8px; }
  .empty-actions { margin-top: 16px; }
  .alert-row { padding: 12px 14px; gap: 10px; }
}
.type-bar { display: flex; flex-wrap: wrap; gap: 6px; padding: 2px 0 4px; }
.type-chip { flex: 0 0 auto; min-height: 30px; padding: 4px 12px; border-radius: 999px; border: 1px solid var(--mc-border); background: transparent; color: var(--mc-text-muted); font-size: 12px; font-weight: 650; white-space: nowrap; }
.type-chip.active { border-color: var(--mc-primary); background: var(--mc-primary-soft); color: var(--mc-primary-strong); }
/* 分类徽标：按分类配色，与左侧类型圆点呼应 */
.badge.type-badge { font-weight: 650; }
.badge.type-badge.oral { background: var(--mc-primary-soft); color: var(--mc-primary-strong); }
.badge.type-badge.injection { background: var(--mc-info-soft); color: var(--mc-info); }
.badge.type-badge.infusion { background: var(--mc-warning-soft, #f6e7c8); color: #8a6413; }
.badge.type-badge.topical { background: var(--mc-surface-2); color: var(--mc-text-muted); }
.badge.type-badge.other { background: var(--mc-surface-2); color: var(--mc-text-muted); }
/* 未到时的圆形按钮：颜色淡一些但仍明显可点，点了就是提前完成 */
/* 剂量是打卡时最需要看清的信息，单独做成醒目的胶囊；时间与计划标题退后 */
.event-dose-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-top: 6px; }
.event-dose { display: inline-flex; align-items: baseline; gap: 2px; padding: 1px 7px; border-radius: 6px; background: var(--mc-primary-soft); color: var(--mc-primary-strong); font-size: 13px; font-weight: 800; line-height: 1.5; letter-spacing: .01em; }
.event-card.overdue .event-dose { background: var(--mc-danger-soft, #fbe3e0); color: var(--mc-danger); }
.event-card.done .event-dose { background: var(--mc-surface-2); color: var(--mc-text-muted); }
.event-time { font-size: 13px; font-weight: 700; color: var(--mc-text); }
.event-plan { font-size: 11.5px; color: var(--mc-text-muted); }
.event-stock { display: inline-flex; align-items: center; padding: 1px 6px; border-radius: 6px; background: var(--mc-surface-2); color: var(--mc-text-muted); font-size: 11.5px; font-weight: 650; line-height: 1.5; white-space: nowrap; }
.event-stock.empty { background: var(--mc-danger-soft, #fbe3e0); color: var(--mc-danger); }
.event-stock-btn { height: 26px; min-height: 26px; padding: 0 7px; border-radius: 6px; font-size: 11.5px; gap: 3px; }
/* 分组内序号：让一屏里十几条用药有明确次序，便于对照纸质记录 */
.event-index { flex: 0 0 auto; min-width: 20px; height: 20px; padding: 0 4px; border-radius: 6px; background: var(--mc-surface-2); color: var(--mc-text-muted); font-size: 11.5px; font-weight: 700; line-height: 20px; text-align: center; }
.event-index.done { background: var(--mc-primary-soft); color: var(--mc-primary-strong); }
.event-index.overdue { background: var(--mc-danger-soft, #fbe3e0); color: var(--mc-danger); }
.check.early { border-color: var(--mc-border); color: var(--mc-text-muted); }
.check.early:hover { border-color: var(--mc-primary); color: var(--mc-primary); }
.early-line { color: var(--mc-primary-strong); font-weight: 600; }
.type-count { display: inline-block; min-width: 15px; margin-left: 4px; padding: 0 4px; border-radius: 999px; background: var(--mc-surface-2); color: var(--mc-text); font-size: 10.5px; font-weight: 700; line-height: 15px; text-align: center; }
.type-chip.active .type-count { background: var(--mc-primary); color: #fff; }
.status-bar { display: flex; flex-wrap: wrap; gap: 6px; padding: 2px 0 8px; }
.status-chip { flex: 0 0 auto; display: inline-flex; align-items: center; gap: 5px; min-height: 34px; padding: 5px 10px; border-radius: 999px; border: 1px solid var(--mc-border); background: var(--mc-surface); color: var(--mc-text-muted); font-size: 12px; font-weight: 650; white-space: nowrap; }
.status-chip b { font-size: 11px; min-width: 16px; padding: 0 4px; border-radius: 999px; background: var(--mc-surface-2); color: var(--mc-text); text-align: center; }
.status-chip.active { border-color: var(--mc-primary); background: var(--mc-primary-soft); color: var(--mc-primary-strong); }
.status-chip.overdue.active, .status-chip.missed.active { border-color: var(--mc-danger); background: var(--mc-danger-soft); color: var(--mc-danger); }
.status-chip.due.active { border-color: var(--mc-info); background: var(--mc-info-soft); color: var(--mc-info); }

/* ---------- 批量补记弹层 ---------- */
/* 手机端优先紧凑：一行一条，勾选框 20px，整行可点（不用精确点中小方块）。 */
.backfill-hint { margin-bottom: 8px; line-height: 1.6; }
.backfill-list { display: flex; flex-direction: column; gap: 6px; }
.backfill-all, .backfill-row {
  display: flex; align-items: center; gap: 9px; width: 100%; text-align: left;
  padding: 8px 10px; border: 1px solid var(--mc-border); border-radius: 11px;
  background: var(--mc-surface); color: var(--mc-text);
}
.backfill-all { position: sticky; top: 0; z-index: 2; background: var(--mc-surface-2); font-size: 13px; font-weight: 700; }
.backfill-row.on { border-color: var(--mc-primary); background: var(--mc-primary-soft); }
.backfill-box {
  flex: 0 0 auto; width: 20px; height: 20px; border-radius: 6px;
  border: 1.5px solid var(--mc-border); background: var(--mc-surface);
  display: inline-flex; align-items: center; justify-content: center; color: #fff;
}
.backfill-box.on { background: var(--mc-primary); border-color: var(--mc-primary); }
.backfill-all-text { flex: 1 1 auto; min-width: 0; }
.backfill-row-main { flex: 1 1 auto; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
.backfill-row-title { font-size: 13.5px; font-weight: 700; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.backfill-row-sub { font-size: 11px; color: var(--mc-text-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.backfill-row .badge { flex: 0 0 auto; }
</style>
