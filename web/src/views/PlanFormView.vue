<template>
  <div class="page narrow">
    <div class="page-head">
      <div style="display:flex;gap:8px;align-items:center">
        <button class="icon-btn" aria-label="返回" @click="router.back()"><AppIcon name="arrowLeft" /></button>
        <div>
          <div class="eyebrow">{{ isNew ? '新建' : '编辑' }}</div>
          <h1>{{ isNew ? '新建用药计划' : '用药计划' }}</h1>
          <p v-if="!isNew && plan" class="tiny muted plan-editor">新增：{{ plan.created_by_name || '—' }}<template v-if="plan.updated_by_name"> ｜ 最后更新：{{ plan.updated_by_name }}</template></p>
        </div>
      </div>
    </div>
    <div v-if="!canSave" class="card readonly-tip" style="margin-bottom:12px">
      <div class="small"><b>你还没有「计划管理」的权限</b></div>
      <p class="tiny muted" style="margin-top:4px">这份计划只能查看。需要新建或改动，请让管理员在「用药本 → 成员与权限 → 设置权限」里给你开通「计划管理」。</p>
    </div>
    <div v-if="!isNew && plan?.medicine_missing" class="card missing-tip" style="margin-bottom:12px">
      <div class="small" style="color:var(--mc-danger);font-weight:700">这个计划关联的药品已被删除</div>
      <p class="tiny muted" style="margin-top:4px;line-height:1.6">当前药品「{{ plan?.medicine_name || '未知' }}」已不在药品表里，打卡时会提示库存不足。请在下面「药品」里重新选择一个现有药品并保存，计划会改挂到新药品上。</p>
    </div>
    <div v-if="loading" class="card muted">加载中…</div>
    <form v-else class="card" @submit.prevent="save">
      <div class="field">
        <label>药品</label>
        <MedicinePicker :model-value="form.medicine_id" :medicines="medicines" placeholder="选择药品" @update:model-value="onMedicineChange" />
      </div>
      <div class="field-row">
        <div class="field"><label>类型</label><SheetSelect v-model="form.type" placeholder="类型" :options="typeOptions" /></div>
        <div v-if="isShot" class="field"><label>打针/输液地点</label><SheetSelect v-model="form.location_id" placeholder="选择医院 / 诊所 / 居家" :options="locationOptions" /></div>
      </div>
      <div v-if="isShot" class="card shot-card">
        <div class="field">
          <label>谁来打针 / 输液</label>
          <div class="chip-row">
            <button v-for="e in executorOptions" :key="e.value" type="button" class="chip" :class="{ active: form.executor_type === e.value }" @click="form.executor_type = e.value">{{ e.label }}</button>
          </div>
        </div>
        <div class="field"><label>执行人姓名（可空）</label><input v-model="form.executor_name" class="input" placeholder="例如：社区医院李医生 / 家属小张" /></div>
        <p class="tiny muted" style="line-height:1.65;margin:0">在医院输液选「护士」；带药水回家打针/输液选「自己」或「家人」；请附近诊所医生帮忙选「医生」。地点可在 <router-link to="/locations" class="link">地点库</router-link> 添加。</p>
      </div>
      <div v-if="form.type === 'infusion'" class="field-row">
        <div class="field"><label>滴速（滴/分钟）</label><input v-model.number="form.drip_rate" type="number" min="0" step="1" class="input" placeholder="如 60" /></div>
        <div class="field"><label>预计时长（分钟）</label><input v-model.number="form.duration_minutes" type="number" min="0" step="1" class="input" placeholder="如 90" /></div>
      </div>
      <div class="field-row">
        <div class="field"><label>每次剂量</label><input v-model.number="form.dose_amount" type="number" min="0.01" step="0.01" class="input" required /></div>
        <div class="field"><label>单位</label><SheetSelect v-model="form.dose_unit" placeholder="单位" :options="doseUnitOptions" searchable allow-custom custom-label="没有合适的单位？自己填" custom-placeholder="例如：滴 / IU" /></div>
      </div>
      <div class="field">
        <label>频率</label>
        <div class="chip-row">
          <button v-for="f in freqOptions" :key="f.value" type="button" class="chip" :class="{ active: form.frequency.type === f.value }" @click="setFrequencyType(f.value)">{{ f.label }}</button>
        </div>
      </div>
      <div v-if="form.frequency.type === 'every_n_days'" class="field"><label>间隔天数</label><input v-model.number="form.frequency.interval_days" type="number" min="1" class="input" /></div>
      <div v-if="form.frequency.type === 'weekly'" class="field">
        <label>星期</label>
        <div class="chip-row"><button v-for="d in [1, 2, 3, 4, 5, 6, 7]" :key="d" type="button" class="chip" :class="{ active: form.frequency.weekdays?.includes(d) }" @click="toggleWeekday(d)">{{ ['一','二','三','四','五','六','日'][d - 1] }}</button></div>
      </div>
      <template v-if="form.frequency.type === 'interval_hours'">
        <div class="field"><label>间隔小时</label><input v-model.number="form.frequency.interval_hours" type="number" min="1" max="72" class="input" /></div>
        <div class="field-row">
          <div class="field"><label>起始日期</label><DateField v-model="startDateValue" placeholder="选择日期" /></div>
          <div class="field"><label>起始时间</label><TimeField v-model="startTimeValue" placeholder="选择时间" /></div>
        </div>
      </template>
      <div v-else-if="form.frequency.type === 'custom_dates'" class="field">
        <label>指定日期与时间</label>
        <p class="tiny muted" style="margin:0 0 8px;line-height:1.6">不规律用药就一天一天排：今天一针、明天两针、后天一针，每个日期的时间点单独填。</p>
        <div class="custom-day-list">
          <div v-for="(d, index) in form.frequency.custom_schedule" :key="index" class="custom-day">
            <div class="custom-day-head"><b>{{ d.date || '未选日期' }}</b><button type="button" class="icon-btn" aria-label="删除这一天" @click="removeCustomDay(index)"><AppIcon name="close" :size="16" /></button></div>
            <div class="field"><label>日期</label><DateField v-model="d.date" placeholder="选择日期" /></div>
            <div class="field"><label>当天时间</label><TimesField v-model="d.timesText" /></div>
          </div>
        </div>
        <button type="button" class="btn btn-outline btn-block" @click="addCustomDay"><AppIcon name="plus" :size="16" />添加一天</button>
        <button type="button" class="btn btn-ghost btn-block batch-toggle" @click="toggleBatch"><AppIcon name="sparkles" :size="16" />批量生成日期（按周复制 / 按疗程）</button>
        <div v-if="showBatch" class="batch-card">
          <div class="view-tabs">
            <button type="button" :class="{ active: batch.mode === 'weekly' }" @click="batch.mode = 'weekly'">按周复制</button>
            <button type="button" :class="{ active: batch.mode === 'course' }" @click="batch.mode = 'course'">按疗程生成</button>
          </div>
          <div class="field"><label>起始日期</label><DateField v-model="batch.startDate" placeholder="选择日期" /></div>
          <template v-if="batch.mode === 'weekly'">
            <div class="field-row">
              <div class="field"><label>连续几周</label><input v-model.number="batch.weeks" type="number" min="1" max="52" class="input" /></div>
              <div class="field"><label>每周时间</label><TimesField v-model="batch.timesText" /></div>
            </div>
            <p class="tiny muted" style="margin:0 0 8px">从起始日期开始，每 7 天复制一天，时间不变。</p>
          </template>
          <template v-else>
            <div class="field-row">
              <div class="field"><label>间隔天数</label><input v-model.number="batch.intervalDays" type="number" min="1" max="60" class="input" placeholder="1 每天，2 隔天" /></div>
              <div class="field"><label>疗程天数</label><input v-model.number="batch.durationDays" type="number" min="1" max="365" class="input" /></div>
            </div>
            <div class="field"><label>每天时间</label><TimesField v-model="batch.timesText" /></div>
            <p class="tiny muted" style="margin:0 0 8px">例如间隔 2 天、疗程 14 天：从起始日期起每 2 天生成一天，共 7 天。</p>
          </template>
          <button type="button" class="btn btn-primary btn-block" @click="applyBatch">生成并追加</button>
        </div>
      </div>
      <div v-else class="field">
        <label>每天时间</label>
        <div class="time-list">
          <div v-for="(slot, index) in timeSlots" :key="index" class="time-row">
            <TimeField :model-value="slot" placeholder="选择时间" @update:model-value="updateSlot(index, $event)" />
            <button v-if="timeSlots.length > 1" type="button" class="icon-btn" aria-label="删除时间" @click="removeSlot(index)"><AppIcon name="close" :size="18" /></button>
          </div>
          <button v-if="timeSlots.length < 12" type="button" class="btn btn-outline btn-block" @click="addSlot"><AppIcon name="plus" :size="16" />添加时间</button>
        </div>
      </div>
      <div class="field-row">
        <div class="field"><label>开始日期</label><DateField v-model="form.start_date" placeholder="选择日期" /></div>
        <div class="field"><label>结束日期（可空）</label><DateField v-model="form.end_date" placeholder="长期" clearable /></div>
      </div>
      <div class="field-row">
        <div class="field"><label>医生</label><input v-model="form.doctor" class="input" /></div>
        <div class="field"><label>医院</label><input v-model="form.hospital" class="input" /></div>
      </div>
      <div class="field"><label>医嘱备注</label><textarea v-model="form.notes" class="textarea" /></div>
      <div class="field" style="display:flex;align-items:center;justify-content:space-between">
        <label style="margin:0">接收提醒</label>
        <label class="switch"><input v-model="form.notifications_enabled" type="checkbox" /><span /></label>
      </div>
      <div class="sheet-foot" style="padding-top:6px">
        <button type="button" class="btn btn-outline btn-block" @click="router.back()">取消</button>
        <button v-if="canSave" class="btn btn-primary btn-block" :disabled="saving">{{ saving ? '保存中…' : isNew ? '创建计划' : '保存修改' }}</button>
      </div>
    </form>
    <!-- 计划详情 → 调整记录：剂量更正历史出库留痕在这里可整批撤销（REQ-MEDCARE-20261212-001）--> 
    <div v-if="!isNew && plan && doseFixes.length" class="card" style="margin-top:14px">
      <div class="section-head" style="margin-top:0"><h2>调整记录</h2><span class="tiny muted">共 {{ doseFixes.length }} 次剂量更正</span></div>
      <div class="list">
        <div v-for="f in doseFixes" :key="f.id" class="card fix-card">
          <div class="fix-line">{{ doseFixSummary(f) }}</div>
          <div class="fix-foot">
            <span class="tiny muted">{{ beijingText(f.created_at) }}<template v-if="f.actor_name"> · {{ f.actor_name }}</template></span>
            <span v-if="f.status === 'reverted'" class="badge pending">已撤销</span>
            <button v-else-if="canUndoDoseFix" class="btn btn-danger btn-xs" :disabled="undoingId === f.id" @click="undoFix(f)">
              {{ undoingId === f.id ? '撤销中…' : '撤销这次更正' }}
            </button>
          </div>
        </div>
      </div>
      <p class="tiny muted" style="margin-top:8px;line-height:1.6">撤销会按更正时留下的原值快照逐条还原，某条记录在更正之后又被改过时系统会拒绝撤销并提示手工盘点。</p>
    </div>
    <div v-if="!isNew && plan && (book.canPlanEdit || book.canPlanDelete)" class="card" style="margin-top:14px">
      <div class="section-head" style="margin-top:0"><h2>计划操作</h2><span class="badge">{{ planDisplayLabel(plan) }}</span></div>
      <div class="list">
        <button v-if="plan.status === 'active'" class="btn btn-outline btn-block" @click="pause">暂停计划</button>
        <button v-if="plan.status === 'paused'" class="btn btn-outline btn-block" @click="resume">恢复计划</button>
        <button v-if="plan.status !== 'ended'" class="btn btn-outline btn-block" @click="end">结束计划</button>
        <button class="btn btn-outline btn-block" @click="openTransfer">转移到其它用药本</button>
        <button class="btn btn-danger btn-block" @click="remove">删除计划</button>
      </div>
    </div>
    <Teleport to="body">
      <div v-if="showTransfer" class="sheet-backdrop" @click.self="showTransfer=false">
        <section class="sheet"><div class="sheet-grab" /><div class="sheet-head"><h2>转移到其它用药本</h2><button class="icon-btn" @click="showTransfer=false"><AppIcon name="close" /></button></div>
          <div class="sheet-body">
            <p class="small muted" style="line-height:1.7;margin-bottom:10px">会把该用药计划及它的用药记录一起转到目标用药本；目标本需要已有该药品。</p>
            <div class="field"><label>目标用药本</label><SheetSelect v-model="transferTarget" placeholder="选择用药本" :options="transferOptions" /></div>
          </div>
          <div class="sheet-foot"><button type="button" class="btn btn-outline btn-block" @click="showTransfer=false">取消</button><button class="btn btn-primary btn-block" :disabled="saving || !transferTarget" @click="doTransfer">{{ saving ? '转移中…' : '确认转移' }}</button></div>
        </section>
      </div>
    </Teleport>
    <!-- 历史计划补出库：保存后发现「已到点但没有出库记录」的提醒弹窗 -->
    <Teleport to="body">
      <div v-if="stockBackfill" class="sheet-backdrop" @click.self="skipStockBackfill">
        <section class="sheet" role="dialog" aria-modal="true">
          <div class="sheet-grab" />
          <div class="sheet-head"><div><div class="eyebrow">历史计划</div><h2>补出库记录？</h2></div><button type="button" class="icon-btn" aria-label="关闭" @click="skipStockBackfill"><AppIcon name="close" :size="18" /></button></div>
          <div class="sheet-body">
            <p class="small" style="line-height:1.7">发现 <b>{{ stockBackfill.count }}</b> 条历史用药没有对应的出库记录，是否补出库记录？</p>
            <p class="tiny muted" style="line-height:1.7">会把这些历史用药标记为已完成，并按先进先出扣减库存。不补则只保存计划，库存不变。</p>
            <p v-if="stockBackfill.items?.length" class="tiny muted" style="line-height:1.7">{{ stockBackfillPreviewText }}</p>
          </div>
          <div class="sheet-foot">
            <button type="button" class="btn btn-outline btn-block" :disabled="stockBackfillSaving" @click="skipStockBackfill">暂不补</button>
            <button type="button" class="btn btn-primary btn-block" :disabled="stockBackfillSaving" @click="confirmStockBackfill">{{ stockBackfillSaving ? '补出库中…' : '补出库记录' }}</button>
          </div>
        </section>
      </div>
    </Teleport>
    <!-- 剂量更正弹窗：自带 Teleport，父组件只管取 preview 与决定要不要写库 -->
    <DoseCorrectionDialog
      :open="doseFixOpen"
      :preview="doseFixPreview"
      :loading="doseFixLoading"
      :saving="doseFixSubmitting"
      @close="doseFix.onClose"
      @scope-change="doseFix.onScopeChange"
      @keep-future="doseFix.onKeepFuture"
      @correct="doseFix.onCorrect"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppIcon from '../components/AppIcon.vue'
import SheetSelect from '../components/SheetSelect.vue'
import MedicinePicker from '../components/MedicinePicker.vue'
import { unitOptions } from '../utils/medicineMeta'
import { planDisplayLabel } from '../utils/plan'
import DateField from '../components/DateField.vue'
import TimeField from '../components/TimeField.vue'
import TimesField from '../components/TimesField.vue'
import { locationApi, medicineApi, planApi, type Location, type Medicine, type Plan } from '../api/medcare'
import { doseFixApi, type DoseFixRecord } from '../api/medcare'
import type { PlanStockBackfillPreview } from '../api/medcare'
import { useBookStore } from '../stores/book'
import { useUIStore } from '../stores/ui'
import { addDays, beijingParts, beijingToISO, formatDateTime, localDate } from '../utils/date'
import {
  DOSE_FIX_PREVIEW_FAILED_TOAST,
  DOSE_FIX_REASON_TEXT,
  DOSE_FIX_UNIT_CHANGED_TOAST,
  doseFixDoneToast,
  doseFixSummary,
  doseFixErrorCode,
  doseFixErrorMessage,
  DOSE_FIX_ERR_NOT_REVERTIBLE,
  DOSE_FIX_ERR_TOO_MANY,
  DOSE_FIX_ERR_VERSION_CONFLICT,
  formatQty,
  useDoseFixFlow,
  type DoseCorrectionPayload,
  type DoseFixDecision,
} from '../utils/doseFix'
import DoseCorrectionDialog from '../components/DoseCorrectionDialog.vue'
import { fetchAllPages } from '../utils/paging'

const route = useRoute()
const router = useRouter()
const book = useBookStore()
// 新建要「用药计划 · 新建」，改期与暂停要「用药计划 · 修改」；两格都没有就整页只读。
const canSave = computed(() => (isNew.value ? book.canPlanCreate : book.canPlanEdit))
const ui = useUIStore()
const isNew = computed(() => !route.params.id || route.params.id === 'new')
const medicines = ref<Medicine[]>([])
const locations = ref<Location[]>([])
const loading = ref(true)
const saving = ref(false)
// 历史计划补出库：保存响应里 stock_backfill.count>0 时弹窗询问（服务端算的数）。
const stockBackfill = ref<PlanStockBackfillPreview | null>(null)
const stockBackfillSaving = ref(false)
const stockBackfillPreviewText = computed(() => {
  const s = stockBackfill.value
  if (!s?.items?.length) return ''
  const head = s.items.slice(0, 5).map((x) => x.local_date + ' ' + x.local_time + ' · ' + x.dose_amount + ' ' + x.dose_unit).join('；')
  return s.count > s.items.length ? head + ' 等共 ' + s.count + ' 条' : head
})
const plan = ref<Plan | null>(null)
const showTransfer = ref(false)
const transferTarget = ref(0)
const transferOptions = computed(() => book.books.filter((b) => b.id !== book.currentId && (b.role === 'owner' || b.role === 'manager')).map((b) => ({ value: b.id, label: b.name + '（' + b.care_recipient_name + '）' })))
const timeSlots = ref<string[]>(['08:00'])
const startDateValue = ref(localDate())
const startTimeValue = ref('08:00')
// ---------- 剂量更正历史出库（REQ-MEDCARE-20261212-001）状态 ----------
// 载入时记住改之前的「每次剂量」：只有剂量数量或单位真的变了，才需要问「历史出库要不要一起更正」，
// 这是规则 5「历史不可改」的唯一例外，必须由用户显式确认。
const origDose = { amount: 0, unit: '', medicineId: 0 }
// 计划详情 → 调整记录：一次更正一行，applied 可整批撤销，reverted 只读
const doseFixes = ref<DoseFixRecord[]>([])
// 撤销入口要两格：路由要「用药计划 · 修改」，handler 另要「药品与库存 · 修改」
const canUndoDoseFix = computed(() => book.canPlanEdit && book.canMedicineEdit)
const undoingId = ref(0)
// 弹窗的「提交中」状态：不能用页面的 saving（保存一开始就为真，会把弹窗按钮全禁用）
const doseFixSubmitting = ref(false)
const doseFixPlanId = computed(() => (isNew.value ? 0 : Number(route.params.id) || 0))
// 弹窗交互（preview / 切范围 / 三种决定）统一走 utils/doseFix，与今日页「从今往后」共用一套口径
const doseFix = useDoseFixFlow({
  bookId: () => book.currentId,
  planId: () => doseFixPlanId.value,
  dose: () => ({ amount: Number(form.dose_amount), unit: String(form.dose_unit || ''), medicineId: Number(form.medicine_id || 0) }),
  toast: (message, type, durationMs) => ui.showToast(message, type, durationMs),
})
const { open: doseFixOpen, preview: doseFixPreview, loading: doseFixLoading } = doseFix
function beijingText(iso?: string) { return iso ? formatDateTime(iso, true) : '' }
const freqOptions = [
  { value: 'daily', label: '每天' },
  { value: 'every_n_days', label: '每 N 天' },
  { value: 'weekly', label: '每周' },
  { value: 'interval_hours', label: '每 N 小时' },
  { value: 'custom_dates', label: '指定日期' },
]
const typeOptions = [
  { value: 'oral', label: '口服' },
  { value: 'injection', label: '注射' },
  { value: 'infusion', label: '输液' },
  { value: 'other', label: '其他' },
]
const executorOptions = [
  { value: 'self', label: '自己' },
  { value: 'family', label: '家人' },
  { value: 'nurse', label: '护士' },
  { value: 'doctor', label: '诊所/医院医生' },
  { value: 'other', label: '其他' },
]
const isShot = computed(() => form.type === 'injection' || form.type === 'infusion')
const medicineOptions = computed(() => medicines.value.map((m) => ({ value: m.id, label: m.name + ' · ' + (m.spec || m.unit) })))
// 单位下拉：常用单位 + 当前药品的库存单位 + 已保存的值（编辑旧计划时不会丢）。
const doseUnitOptions = computed(() => {
  const set = new Set(unitOptions().map((o) => String(o.value)))
  const med = medicines.value.find((m) => m.id === form.medicine_id)
  if (med?.unit) set.add(med.unit)
  if (form.dose_unit) set.add(String(form.dose_unit))
  return [...set].map((v) => ({ value: v, label: v }))
})
// 选药品时把单位同步成该药的库存单位；用户仍可再改（比如库存按盒、每次按片）。
function onMedicineChange(id: string | number) {
  form.medicine_id = Number(id)
  const med = medicines.value.find((m) => m.id === form.medicine_id)
  if (med?.unit) form.dose_unit = med.unit
}
const locationOptions = computed(() => [{ value: 0, label: '不指定' }, ...locations.value.map((l) => ({ value: l.id, label: l.name }))])
const form = reactive<any>({
  medicine_id: 0, location_id: 0, title: '', type: 'oral', dose_amount: 1, dose_unit: '片',
  frequency: { type: 'daily', times: ['08:00'], interval_days: 2, weekdays: [1, 3, 5], interval_hours: 8, start_at: '', custom_schedule: [] as { date: string; timesText: string }[] },
  start_date: localDate(), end_date: '', timezone: 'Asia/Shanghai', doctor: '', hospital: '', executor_type: 'self', executor_name: '', drip_rate: 0, duration_minutes: 0, notes: '',
  notifications_enabled: true, version: 0,
})
// 从药品基础信息页的「用药计划」入口进来时带 from=medicine：保存后回该药品详情页重新加载计划，
// 不再跳到计划菜单（/plans）。其它入口（计划菜单、今日页）保持原行为。
function afterSavePath(): string {
  if (route.query.from === 'medicine') {
    const mid = Number(route.query.medicine_id || form.medicine_id || plan.value?.medicine_id || 0)
    if (mid > 0) return '/medicines/' + mid
  }
  return '/plans'
}
function toggleWeekday(d: number) {
  const list = form.frequency.weekdays || []
  form.frequency.weekdays = list.includes(d) ? list.filter((x: number) => x !== d) : [...list, d].sort((a: number, b: number) => a - b)
}
function updateSlot(index: number, value: string) { timeSlots.value[index] = value }
function addSlot() { if (timeSlots.value.length < 12) timeSlots.value.push('12:00') }
function removeSlot(index: number) { timeSlots.value.splice(index, 1) }

function openTransfer() {
  if (!transferOptions.value.length) { ui.showToast('没有其它可转移的用药本（需你对目标本有管理权限）', 'error'); return }
  transferTarget.value = transferOptions.value[0].value
  showTransfer.value = true
}
async function doTransfer() {
  if (!plan.value || !transferTarget.value) return
  saving.value = true
  try {
    await planApi.transfer(book.currentId!, plan.value.id, { target_book_id: transferTarget.value })
    showTransfer.value = false
    ui.showToast('已转移到目标用药本')
    router.push('/plans')
  } catch (e: any) { ui.showToast(e?.response?.data?.message || '转移失败', 'error') }
  finally { saving.value = false }
}
async function load() {
  if (!book.currentId) return
  loading.value = true
  try {
    // 药品与地点都可能超过一页，逐页取全，避免下拉里选不到已有药品
    const [m, l] = await Promise.all([
      fetchAllPages<Medicine>(async (page, pageSize) => {
        const res = await medicineApi.list(book.currentId!, { page, pageSize })
        return { items: (res.data?.data?.items || []) as Medicine[], total: Number(res.data?.data?.total) || 0 }
      }),
      locationApi.list(book.currentId),
    ])
    medicines.value = m
    locations.value = l.data?.data || []
    // 从药品详情「新建计划」进来时带 ?medicine_id=，预选该药品并带上单位，少点两下。
    if (isNew.value) {
      const mid = Number(route.query.medicine_id || 0)
      const picked = mid ? m.find((x) => x.id === mid) : null
      if (picked) {
        form.medicine_id = picked.id
        if (picked.unit) form.dose_unit = picked.unit
      }
    }
    if (!isNew.value) {
      const res = await planApi.get(book.currentId, Number(route.params.id))
      plan.value = res.data?.data?.plan
      if (plan.value) {
        Object.assign(form, {
          medicine_id: plan.value.medicine_id,
          location_id: plan.value.location_id || 0,
          title: plan.value.title,
          type: plan.value.type,
          dose_amount: plan.value.dose_amount,
          dose_unit: plan.value.dose_unit,
          frequency: {
            type: plan.value.frequency.type,
            times: plan.value.frequency.times || [],
            interval_days: plan.value.frequency.interval_days || 2,
            weekdays: plan.value.frequency.weekdays || [],
            interval_hours: plan.value.frequency.interval_hours || 8,
            start_at: plan.value.frequency.start_at || '',
            custom_schedule: (plan.value.frequency.custom_schedule || []).map((d) => ({ date: d.date, timesText: (d.times || []).join(', ') })),
          },
          start_date: plan.value.start_date,
          end_date: plan.value.end_date || '',
          timezone: plan.value.timezone,
          doctor: plan.value.doctor || '',
          hospital: plan.value.hospital || '',
          executor_type: plan.value.executor_type || 'self',
          executor_name: plan.value.executor_name || '',
          drip_rate: plan.value.drip_rate || 0,
          duration_minutes: plan.value.duration_minutes || 0,
          notes: plan.value.notes || '',
          notifications_enabled: plan.value.notifications_enabled,
          version: plan.value.version,
        })
        if (plan.value.frequency.times?.length) timeSlots.value = [...plan.value.frequency.times]
        if (plan.value.frequency.start_at) {
          const parts = beijingParts(plan.value.frequency.start_at)
          startDateValue.value = parts.date
          startTimeValue.value = parts.time
        }
        // 记住进页面时的剂量：保存时据此判断要不要问历史更正
        origDose.amount = Number(plan.value.dose_amount)
        origDose.unit = String(plan.value.dose_unit || '')
        origDose.medicineId = Number(plan.value.medicine_id || 0)
      }
      await loadDoseFixes()
    }
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '读取计划失败', 'error')
  } finally {
    loading.value = false
  }
}

function setFrequencyType(type: string) {
  form.frequency.type = type
  if (type === 'custom_dates' && !(form.frequency.custom_schedule || []).length) {
    form.frequency.custom_schedule = [{ date: localDate(), timesText: '08:00' }]
  }
}
function addCustomDay() { (form.frequency.custom_schedule || (form.frequency.custom_schedule = [])).push({ date: localDate(), timesText: '08:00' }) }
function removeCustomDay(index: number) { form.frequency.custom_schedule.splice(index, 1) }
const showBatch = ref(false)
const batch = reactive({ mode: 'course', startDate: localDate(), intervalDays: 1, durationDays: 7, weeks: 4, timesText: '08:00' })
function toggleBatch() {
  showBatch.value = !showBatch.value
  if (showBatch.value) batch.startDate = form.start_date || localDate()
}
function parseTimeList(raw: string) { return String(raw || '').split(/[,，、\s]+/).map((s) => s.trim()).filter(Boolean) }
function applyBatch() {
  const times = parseTimeList(batch.timesText)
  if (!times.length) { ui.showToast('请至少填写一个时间', 'error'); return }
  if (!batch.startDate) { ui.showToast('请选择起始日期', 'error'); return }
  const dates: string[] = []
  if (batch.mode === 'weekly') {
    const weeks = Math.max(1, Math.min(52, Number(batch.weeks) || 1))
    for (let i = 0; i < weeks; i++) dates.push(addDays(batch.startDate, i * 7))
  } else {
    const interval = Math.max(1, Math.min(60, Number(batch.intervalDays) || 1))
    const duration = Math.max(1, Math.min(365, Number(batch.durationDays) || 1))
    for (let offset = 0; offset < duration; offset += interval) dates.push(addDays(batch.startDate, offset))
  }
  const map = new Map<string, { date: string; timesText: string }>()
  for (const d of form.frequency.custom_schedule || []) map.set(d.date, { ...d })
  for (const date of dates) {
    const old = map.get(date)
    const merged = old ? [...new Set([...parseTimeList(old.timesText), ...times])] : times
    map.set(date, { date, timesText: merged.join(', ') })
  }
  form.frequency.custom_schedule = [...map.values()].sort((a, b) => a.date.localeCompare(b.date))
  showBatch.value = false
  ui.showToast('已生成 ' + dates.length + ' 天')
}
function customSchedulePayload() {
  return (form.frequency.custom_schedule || [])
    .map((d: { date: string; timesText: string }) => ({ date: d.date, times: String(d.timesText || '').split(/[,，、\s]+/).map((x: string) => x.trim()).filter(Boolean) }))
    .filter((d: { date: string; times: string[] }) => d.date && d.times.length)
}

// ---------- 剂量更正历史出库（REQ-MEDCARE-20261212-001）----------

/** 计划详情 → 调整记录：读取本计划的剂量更正批次（含已撤销）。 */
async function loadDoseFixes() {
  if (!book.currentId || isNew.value || !book.canMedicineView) { doseFixes.value = []; return }
  try {
    const res = await doseFixApi.list(book.currentId, { plan_id: Number(route.params.id) })
    doseFixes.value = (res.data?.data?.items || []) as DoseFixRecord[]
  } catch (e: any) {
    doseFixes.value = []
    ui.showToast(e?.response?.data?.message || '读取调整记录失败', 'error')
  }
}

/** 整批撤销一次更正：二次确认走 ConfirmHost（禁原生弹窗），成功后刷新计划与库存。 */
async function undoFix(f: DoseFixRecord) {
  if (!book.currentId || undoingId.value) return
  const ok = await ui.confirm({
    title: '撤销这次剂量更正？',
    message: `会把 ${f.date_from} ~ ${f.date_to} 的 ${f.event_count} 条用药记录改回 ${formatQty(f.dose_before_amount)} ${f.dose_before_unit || f.unit}，出库流水、批次余量与库存一起还原。\n某条记录在更正之后又被改动过时，系统会拒绝撤销并提示手工盘点。`,
    confirmText: '撤销这次更正',
  })
  if (!ok) return
  undoingId.value = f.id
  try {
    // 乐观锁：带上当前计划版本，别人先改过就报 2007，不能拿旧数字改账
    await doseFixApi.undo(book.currentId, f.id, { plan_version: Number(plan.value?.version || form.version || 0) })
    ui.showToast('已撤销这次剂量更正，库存与历史出库已还原')
  } catch (e: any) {
    const code = doseFixErrorCode(e)
    // 2007 版本冲突 / 2020 超上限 / 2021 记录又被改过：后端原文直接给用户看，并重新拉一遍最新状态
    if (code === DOSE_FIX_ERR_VERSION_CONFLICT) ui.showToast(doseFixErrorMessage(e, '数据已被其他成员更新，请刷新后重试'), 'error', 6000)
    else if (code === DOSE_FIX_ERR_NOT_REVERTIBLE || code === DOSE_FIX_ERR_TOO_MANY) ui.showToast(doseFixErrorMessage(e), 'error', 8000)
    else ui.showToast(doseFixErrorMessage(e, '撤销失败'), 'error')
  } finally {
    undoingId.value = 0
    // 无论成功失败都回到最新状态：load() 里会一起重拉调整记录与计划版本
    await load()
  }
}

/**
 * 保存前问一次：只有「每次剂量」的数量或单位真的变了才请求 preview。
 * 弹窗交互（取 preview、切范围重算、预览失败兜底、三种决定）统一走 utils/doseFix 的 useDoseFixFlow，
 * 与今日页「调整 → 从今往后」共用同一套口径。
 */
async function askDoseFix(): Promise<{ decision: DoseFixDecision; payload: DoseCorrectionPayload | null; reason: string }> {
  const doseChanged = Number(form.dose_amount) !== Number(origDose.amount) || String(form.dose_unit || '') !== String(origDose.unit || '')
  // 换药也要问一次：后端会返回 reason=medicine_changed，历史挂在旧药上不能跨药更正
  const medicineChanged = Number(form.medicine_id) !== Number(origDose.medicineId)
  if (!doseChanged && !medicineChanged) return { decision: 'none', payload: null, reason: '' }
  if (!book.currentId || isNew.value) return { decision: 'none', payload: null, reason: '' }
  return doseFix.ask()
}

function openStockBackfill(preview: any): boolean {
  const count = Number(preview?.count || 0)
  if (!(count > 0)) return false
  stockBackfill.value = preview as PlanStockBackfillPreview
  return true
}
async function confirmStockBackfill() {
  const s = stockBackfill.value
  if (!s || !book.currentId) return
  stockBackfillSaving.value = true
  try {
    const res = await planApi.backfillStock(book.currentId, s.plan_id)
    const d = res.data?.data || {}
    const failed = Number(d.failed || 0)
    if (failed) ui.showToast('已补出库 ' + (d.completed || 0) + ' 条，' + failed + ' 条没补上：' + (d.failures?.[0]?.message || '库存不足'), 'error', 6000)
    else ui.showToast('已补出库 ' + (d.completed || 0) + ' 条', 'info', 6000)
    stockBackfill.value = null
    router.replace(afterSavePath())
  } catch (e: any) { ui.showToast(e?.response?.data?.message || '补出库失败', 'error') }
  finally { stockBackfillSaving.value = false }
}
function skipStockBackfill() { if (stockBackfillSaving.value) return; stockBackfill.value = null; router.replace(afterSavePath()) }

async function save() {
  if (!book.currentId || !form.medicine_id) { ui.showToast('请选择药品', 'error'); return }
  if (form.dose_amount <= 0) { ui.showToast('剂量必须大于 0', 'error'); return }
  const times = timeSlots.value.filter(Boolean)
  if (form.frequency.type === 'custom_dates') {
    if (!customSchedulePayload().length) { ui.showToast('请至少添加一个有时间的用药日期', 'error'); return }
  } else if (form.frequency.type !== 'interval_hours' && !times.length) { ui.showToast('请至少添加一个时间', 'error'); return }
  saving.value = true
  try {
    const payload: any = {
      ...form,
      location_id: form.location_id || null,
      title: form.title || ((medicines.value.find((m) => m.id === form.medicine_id)?.name || '') + '用药'),
      frequency: {
        ...form.frequency,
        times: form.frequency.type === 'interval_hours' || form.frequency.type === 'custom_dates' ? [] : times,
        start_at: form.frequency.type === 'interval_hours' ? beijingToISO(startDateValue.value, startTimeValue.value) : '',
        ...(form.frequency.type === 'custom_dates' ? { custom_schedule: customSchedulePayload() } : {}),
      },
    }
    if (!payload.end_date) delete payload.end_date
    let skippedTimes: string[] = []
    if (isNew.value) {
      const res = await planApi.create(book.currentId, payload)
      skippedTimes = res.data?.data?.skipped_today_times || []
      if (skippedTimes.length) ui.showToast('计划已保存。今天的 ' + skippedTimes.join('、') + ' 已过，将从明天开始提醒', 'info', 6000)
      else ui.showToast('计划已保存')
      if (openStockBackfill(res.data?.data?.stock_backfill)) return
      router.replace(afterSavePath())
      return
    }
    // 改剂量先问一次历史出库要不要一起更正：关窗＝中止保存（不发 PUT、不跳路由）
    const ask = await askDoseFix()
    if (ask.decision === 'abort') return
    if (ask.payload) payload.dose_correction = ask.payload
    // 用户已经做了决定，接下来才是真正写库：此时才把弹窗置成提交中
    doseFixSubmitting.value = true
    const res = await planApi.update(book.currentId, Number(route.params.id), payload)
    const applied = (res.data?.data?.dose_fix || null) as DoseFixRecord | null
    const warn = String(res.data?.data?.dose_fix_warning || '')
    // 提示优先级：真更正了 > 服务端拒绝原因 > 不弹窗原因 > 预览失败 > 普通保存
    const reasonText = DOSE_FIX_REASON_TEXT[ask.reason] || ''
    if (applied) ui.showToast(doseFixDoneToast(applied), 'info', 6000)
    else if (warn) ui.showToast(warn, 'info', 6000)
    else if (ask.reason === 'preview_failed') ui.showToast('计划已保存；' + DOSE_FIX_PREVIEW_FAILED_TOAST, 'info', 6000)
    else if (ask.decision === 'unit_changed') ui.showToast(DOSE_FIX_UNIT_CHANGED_TOAST, 'info', 6000)
    else if (reasonText) ui.showToast('计划已保存；' + reasonText, 'info', 6000)
    else ui.showToast('计划已保存')
    if (openStockBackfill(res.data?.data?.stock_backfill)) return
    router.replace(afterSavePath())
  } catch (e: any) {
    ui.showToast(e?.response?.data?.message || '保存失败', 'error')
  } finally {
    doseFix.close()
    doseFixSubmitting.value = false
    saving.value = false
  }
}
async function pause() { await planApi.pause(book.currentId!, Number(route.params.id)); ui.showToast('已暂停'); load() }
async function resume() { await planApi.resume(book.currentId!, Number(route.params.id)); ui.showToast('已恢复'); load() }
async function end() {
  if (await ui.confirm({ title: '结束计划？', message: '结束后不再生成未来事件，历史记录保留。', confirmText: '结束' })) {
    await planApi.end(book.currentId!, Number(route.params.id)); ui.showToast('已结束'); load()
  }
}
async function remove() {
  if (await ui.confirm({ title: '删除计划？', message: '历史事件会保留，之后不再生成新事件。', confirmText: '删除' })) {
    await planApi.remove(book.currentId!, Number(route.params.id)); ui.showToast('已删除'); router.push('/plans')
  }
}
onMounted(load)
// 切换用药本后编辑中的计划已不属于当前本，回到计划列表。
watch(() => book.currentId, () => { if (!isNew.value) router.replace('/plans') })
</script>

<style scoped>
.missing-tip { border-color: var(--mc-danger); }
.shot-card { margin-bottom: 12px; background: var(--mc-surface-2); }
.custom-day-list { display: grid; gap: 10px; margin-bottom: 10px; }
.batch-toggle { margin-top: 8px; }
.batch-card { margin-top: 10px; padding: 12px; border: 1px dashed var(--mc-border); border-radius: 12px; background: var(--mc-surface); }
.view-tabs { display: flex; gap: 6px; margin-bottom: 10px; }
.view-tabs button { flex: 1; border: 1px solid var(--mc-border); background: var(--mc-surface); color: var(--mc-text-muted); padding: 7px; border-radius: 8px; font-weight: 700; }
.view-tabs button.active { background: var(--mc-primary-soft); color: var(--mc-primary-strong); border-color: var(--mc-primary); }
.custom-day { padding: 10px 12px 4px; border: 1px solid var(--mc-border); border-radius: 12px; background: var(--mc-surface-2); }
.custom-day-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 6px; font-size: 13px; }

.plan-editor { margin-top: 4px; }
.switch { position: relative; display: inline-flex; width: 42px; height: 26px; }
.switch input { opacity: 0; width: 0; height: 0; }
.switch span { position: absolute; inset: 0; border-radius: 999px; background: var(--mc-surface-2); border: 1px solid var(--mc-border); transition: .15s; }
.switch span::after { content: ''; position: absolute; width: 20px; height: 20px; left: 2px; top: 2px; border-radius: 50%; background: #fff; box-shadow: 0 1px 4px rgba(0,0,0,.15); transition: .15s; }
.switch input:checked + span { background: var(--mc-primary); border-color: var(--mc-primary); }
.switch input:checked + span::after { transform: translateX(16px); }
.time-list { display: grid; gap: 6px; }
.time-row { display: flex; gap: 6px; align-items: center; }
.time-row > :first-child { flex: 1 1 auto; min-width: 0; }
.time-row > .icon-btn { width: 40px; height: 40px; }
/* 计划详情 → 调整记录：一次剂量更正一行 */
.fix-card { padding: 10px 12px; }
.fix-line { font-size: 12.5px; line-height: 1.55; overflow-wrap: anywhere; }
.fix-foot { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-top: 6px; flex-wrap: wrap; }
.fix-foot .btn { flex: 0 0 auto; }
</style>
