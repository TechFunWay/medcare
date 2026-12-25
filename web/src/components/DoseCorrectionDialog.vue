<template>
  <Teleport to="body">
    <div v-if="open" class="sheet-backdrop dose-mask">
      <section class="dose-sheet" role="dialog" aria-modal="true" :aria-label="titleText" tabindex="-1" ref="sheetEl">
        <h3 class="dose-h">{{ titleText }}</h3>
        <p class="dose-lead">{{ leadText }}</p>

        <div class="dose-compare">
          <s>{{ fmt(preview?.dose_before_amount) }} {{ preview?.dose_before_unit }}</s>
          <span>→</span>
          <b>{{ fmt(preview?.dose_after_amount) }} {{ preview?.dose_after_unit }} / 次</b>
          <em>已按旧剂量出库 {{ loading ? CALC : num(preview?.event_count) }} 条</em>
        </div>

        <!-- 三格影响数据：切范围期间用占位符顶掉旧数字，避免上一个范围的结果冒充新结果 -->
        <div class="dose-impact" :aria-busy="loading ? 'true' : 'false'">
          <div class="dose-imp">
            <b>{{ loading ? CALC : num(preview?.event_count) }}</b>
            <span>{{ loading ? CALC : '条已完成记录' }}</span>
          </div>
          <div class="dose-imp warn">
            <b>{{ loading ? CALC : fmt(Math.abs(Number(preview?.delta_total) || 0)) + ' ' + (preview?.stock_unit || '') }}</b>
            <span>{{ loading ? CALC : (Number(preview?.delta_total) < 0 ? '需退回' : '需补扣') }}</span>
          </div>
          <div class="dose-imp" :class="hasDebt ? 'bad' : 'ok'">
            <b>{{ loading ? CALC : fmt(preview?.stock_before) + ' → ' + fmt(preview?.stock_after) }}</b>
            <span>{{ loading ? CALC : '库存（' + (preview?.stock_unit || '') + (hasDebt ? '，欠账' : '') + '）' }}</span>
          </div>
        </div>
        <p v-if="loading" class="dose-recalc"><AppIcon name="refresh" :size="13" />正在按新范围重新计算影响…</p>

        <div class="dose-sec">
          <div class="dose-sec-t">更正哪个时间段</div>
          <div class="dose-chips" role="group" aria-label="更正哪个时间段">
            <button
              v-for="opt in scopeOptions"
              :key="opt.key"
              type="button"
              class="dose-chip"
              :class="{ on: opt.key === scope }"
              :disabled="busy"
              @click="pickScope(opt.key)"
            >{{ opt.label }}<b v-if="!loading && opt.events !== null">{{ num(opt.events) }}</b></button>
          </div>
        </div>

        <div v-if="scope === 'custom'" class="dose-custom">
          <div class="field">
            <label>起始日期（必填）</label>
            <DateField :model-value="customFrom" placeholder="选择起始日期" @update:model-value="setCustomFrom" />
          </div>
          <div class="field">
            <label>结束日期（可空）</label>
            <DateField :model-value="customTo" placeholder="到今天" clearable @update:model-value="setCustomTo" />
          </div>
        </div>
        <p v-if="scope === 'custom' && !customFrom" class="dose-warn">选好起始日期才会重新算影响。</p>

        <ul v-if="!loading" class="dose-excl">
          <li v-if="Number(preview?.skipped_missed) > 0 || Number(preview?.skipped_skipped) > 0">漏服 {{ num(preview?.skipped_missed) }} 次、跳过 {{ num(preview?.skipped_skipped) }} 次当时没出库，不参与更正</li>
          <li v-if="Number(preview?.pending_count) > 0">待用药 {{ num(preview?.pending_count) }} 次自动按 {{ fmt(preview?.dose_after_amount) }} {{ preview?.dose_after_unit }} 扣，不用管</li>
          <li v-if="Number(preview?.skipped_no_movement) > 0">{{ num(preview?.skipped_no_movement) }} 条当时勾了「不扣库存」，没有出库量可改，跳过不改</li>
          <li v-if="Number(preview?.partial_events) > 0">{{ num(preview?.partial_events) }} 条当时库存不足只扣了一部分，差额按实际出库量算</li>
          <li v-if="firstBatch">补扣从 {{ firstBatch.expiry_date || '未设有效期' }} 到期的 {{ firstBatch.batch_no }} 批次先出</li>
          <li v-else-if="needDeduct">当前没有可用批次，补扣会记成欠账</li>
        </ul>

        <div v-if="!loading" class="dose-note">
          <b>更正后：</b>{{ num(preview?.event_count) }} 条用药记录显示 {{ fmt(preview?.dose_after_amount) }} {{ preview?.dose_after_unit }}，出入库明细里那 {{ num(preview?.event_count) }} 条出库直接改成 {{ fmt(preview?.dose_after_amount) }} {{ preview?.dose_after_unit }}（不额外多记一条），批次余量与库存一起{{ Number(preview?.delta_total) < 0 ? '回升到' : '降到' }} {{ fmt(preview?.stock_after) }} {{ preview?.stock_unit }}。
        </div>
        <div v-if="!loading && blockText" class="dose-note bad">{{ blockText }}</div>
        <div v-if="!loading && hasDebt" class="dose-note bad">
          <b>库存不够，会扣成负数：</b>要补扣 {{ fmt(Math.abs(Number(preview?.delta_total) || 0)) }} {{ preview?.stock_unit }}，现在只有 {{ fmt(preview?.stock_before) }} {{ preview?.stock_unit }}，更正后库存记 <b>{{ fmt(preview?.stock_after) }} {{ preview?.stock_unit }}</b>（欠 {{ fmt(preview?.debt) }} {{ preview?.stock_unit }}）。下次入库会自动正负相抵，不需要手工找平。
        </div>

        <div class="dose-actions">
          <button type="button" class="btn btn-ghost" :disabled="busy" @click="onCancel">取消</button>
          <button type="button" class="btn btn-outline" :disabled="busy" @click="onKeepFuture">只改未来</button>
          <button type="button" class="btn btn-primary" :disabled="busy || !canCorrect" @click="onCorrect">{{ saving ? '提交中…' : '更正历史出库' }}</button>
        </div>
        <p class="dose-note-foot">本次更正会记入计划调整记录与出入库明细，可在「计划详情 → 调整记录」整批撤销。</p>
      </section>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import AppIcon from './AppIcon.vue'
import DateField from './DateField.vue'
import type { DoseFixPreview } from '../api/medcare'
import { formatQty } from '../utils/doseFix'

// 剂量更正历史出库弹窗（REQ-MEDCARE-20261212-001）。
//
// 只做展示与选择：条数、差额、库存前后、欠账全部来自后端 preview（doseFixPreviewDTO），
// 前端不估算任何一个数字；preview 请求与最终提交都由父组件负责。
const props = defineProps<{
  open: boolean
  /** 后端算好的影响预览；切范围时父组件保留旧值，本组件用 loading 顶掉旧数字 */
  preview: DoseFixPreview | null
  /** preview 请求中 */
  loading?: boolean
  /** 用户已决定、父组件正在保存：按钮置灰防止重复提交 */
  saving?: boolean
}>()

const emit = defineEmits<{
  /** 关闭＝取消整个操作：不发 PUT / adjust，计划与库存保持原样 */
  (e: 'close'): void
  (e: 'scope-change', scope: string, dateFrom: string, dateTo: string): void
  (e: 'keep-future'): void
  (e: 'correct', scope: string, dateFrom: string, dateTo: string): void
}>()

const CALC = '…'
// 后端 scopes 只给「与当前区间不同」的选项，当前这一项的标签要自己补上（文案与静态稿一致）。
const SCOPE_LABELS: Record<string, string> = {
  plan: '计划时段内已出库',
  last_90: '最近 90 天',
  last_30: '最近 30 天',
  custom: '自定义',
}
const SCOPE_ORDER = ['plan', 'last_90', 'last_30', 'custom']

const sheetEl = ref<HTMLElement | null>(null)
const scope = ref('plan')
const customFrom = ref('')
const customTo = ref('')

const busy = computed(() => !!props.loading || !!props.saving)
const hasDebt = computed(() => Number(props.preview?.debt || 0) > 0)
// 补扣方向与先出批次：都读后端 batches（FEFO 顺序，最多 3 条），前端不排序不估算。
const needDeduct = computed(() => Number(props.preview?.delta_total || 0) > 0)
const firstBatch = computed(() => (props.preview?.batches || [])[0] || null)
// 后端判定这个范围不能更正时（超过单次上限 / 没有可改记录 / 缺权限…），锁住主按钮并说明原因。
const blockText = computed(() => {
  const p = props.preview
  if (!p || p.prompt_required) return ''
  if (p.reason === 'too_many') return `这个范围待更正 ${num(p.event_count)} 条，超过单次上限${Number(p.max_events) > 0 ? ' ' + num(p.max_events) + ' 条' : ''}；请改用更短的时间范围（例如「最近 30 天」或自定义到最近一段）。`
  if (p.reason === 'no_history') return '这个范围内没有需要更正的已完成出库，这条范围不用改；可点「只改未来」保存。'
  if (p.reason === 'permission') return '更正历史出库要动库存，需要「药品与库存 · 修改」权限；没有这一格时只能「只改未来」。'
  if (p.reason === 'config_never') return '设置里已关掉「改剂量时询问是否更正历史」，只能「只改未来」。'
  if (p.reason === 'unit_changed') return '剂量单位变了，系统不换算历史出库；只能「只改未来」，历史请到药品库存手工盘点。'
  if (p.reason === 'medicine_changed') return '这次保存还把计划换到了别的药品，历史出库挂在旧药上，不能跨药更正；只能「只改未来」。'
  return '这个范围暂时不能更正，可换个范围或点「只改未来」。'
})
const canCorrect = computed(() => !blockText.value && (scope.value !== 'custom' || !!customFrom.value))
const titleText = computed(() => `剂量改成 ${fmt(props.preview?.dose_after_amount)} ${props.preview?.dose_after_unit || ''}了，之前的出库要一起更正吗？`)
const leadText = computed(() => {
  const p = props.preview
  const tail = Number(p?.delta_total || 0) < 0 ? '现在改小了，之前多扣了库存。' : '现在改大了，之前少扣了库存。'
  return `这份计划从 ${p?.plan_start_date || '—'} 起一直是按 ${fmt(p?.dose_before_amount)} ${p?.dose_before_unit || ''} 打卡出库的；${tail}`
})

// 当前范围的条数取顶层 event_count（后端把这一项从 scopes 里省掉了），
// 其它范围取 scopes 里服务端算好的真实条数；自定义没有预设区间，不给条数。
const scopeOptions = computed(() => {
  const p = props.preview
  const byKey = new Map<string, { label: string; events: number }>()
  for (const s of p?.scopes || []) byKey.set(s.key, { label: s.label || SCOPE_LABELS[s.key] || s.key, events: Number(s.events) })
  const out: { key: string; label: string; events: number | null }[] = []
  const seen = new Set<string>()
  for (const key of SCOPE_ORDER) {
    const hit = byKey.get(key)
    if (hit) { out.push({ key, label: hit.label, events: hit.events }); seen.add(key); continue }
    if (p && key === (p.scope || scope.value)) { out.push({ key, label: SCOPE_LABELS[key] || key, events: Number(p.event_count) }); seen.add(key); continue }
    if (key === 'custom') { out.push({ key, label: SCOPE_LABELS.custom, events: null }); seen.add(key) }
  }
  if (!seen.has('custom')) out.push({ key: 'custom', label: SCOPE_LABELS.custom, events: null })
  return out
})

function fmt(value?: number | null): string { return formatQty(value) }
function num(value?: number | null): string { return String(Number(value || 0)) }

function pickScope(key: string) {
  if (busy.value) return
  if (key === scope.value && key !== 'custom') return
  scope.value = key
  if (key !== 'custom') { emit('scope-change', key, '', ''); return }
  // 第一次切到自定义：起始日期默认用后端算好的计划起始日，用户仍可改。
  if (!customFrom.value) customFrom.value = props.preview?.plan_start_date || props.preview?.date_from || ''
  if (!customFrom.value) return
  if (customTo.value && customTo.value < customFrom.value) customTo.value = ''
  emit('scope-change', 'custom', customFrom.value, customTo.value)
}
function setCustomFrom(value: string) {
  customFrom.value = value || ''
  if (!customFrom.value) return
  if (customTo.value && customTo.value < customFrom.value) customTo.value = ''
  emit('scope-change', 'custom', customFrom.value, customTo.value)
}
function setCustomTo(value: string) {
  customTo.value = value || ''
  if (!customFrom.value) return
  if (customTo.value && customTo.value < customFrom.value) { customTo.value = ''; return }
  emit('scope-change', 'custom', customFrom.value, customTo.value)
}

// 弹窗里显示的范围永远跟服务端算过的那一次一致：preview 一换就同步（含失败回退）。
watch(() => props.preview, (p) => {
  if (!p) return
  scope.value = p.scope || 'plan'
}, { immediate: true })
watch(() => props.open, (open) => {
  if (!open) { customFrom.value = ''; customTo.value = ''; return }
  void nextTick(() => sheetEl.value?.focus())
})

function onCancel() {
  // 「取消」按钮 / Esc 都算「取消整个操作」：保存流程直接中止，不发任何写请求。
  // 点遮罩不再关闭——拖动选字鼠标移出弹窗会误触（2026-12-24 用户定调）。
  // 只在真正提交时锁住；重算影响的过程中也要能让用户退出。
  if (props.saving) return
  emit('close')
}
function onKeydown(event: KeyboardEvent) {
  if (props.open && event.key === 'Escape') onCancel()
}
onMounted(() => window.addEventListener('keydown', onKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown))
function onKeepFuture() { if (!busy.value) emit('keep-future') }
function onCorrect() {
  if (busy.value || !canCorrect.value) return
  const custom = scope.value === 'custom'
  emit('correct', scope.value, custom ? customFrom.value : '', custom ? customTo.value : '')
}
</script>

<style scoped>
/* 手机端＝底部弹层（遮罩沿用全局 .sheet-backdrop），≥760px＝居中弹窗；配色只用 --mc-* 令牌。 */
/* 不抬 z-index：全局 .sheet-backdrop 一律 80，靠 teleport 追加顺序压住上层弹层；
   本弹窗里的日期选择（DateField）也 teleport 到 body，若这里抬到 90，日历会被自己盖住。 */
.dose-sheet {
  width: 100%; max-width: 520px; max-height: 92dvh; overflow-y: auto; overscroll-behavior: contain;
  background: var(--mc-surface); border-radius: 20px 20px 0 0; padding: 14px 14px calc(14px + env(safe-area-inset-bottom));
  animation: dose-in .22s cubic-bezier(.22, 1, .36, 1); outline: none;
}
@keyframes dose-in { from { transform: translateY(24px); opacity: .6; } to { transform: translateY(0); opacity: 1; } }
.dose-h { font-size: 16px; line-height: 1.35; font-weight: 700; color: var(--mc-text); overflow-wrap: anywhere; }
.dose-lead { margin-top: 6px; font-size: 12px; line-height: 1.65; color: var(--mc-text-muted); }
.dose-compare {
  display: flex; align-items: center; flex-wrap: wrap; gap: 6px; margin-top: 12px; padding: 9px 10px;
  border-radius: 13px; border: 1px solid var(--mc-primary); background: var(--mc-primary-soft);
  font-size: 13px; font-weight: 700; color: var(--mc-primary-strong);
}
.dose-compare s { color: var(--mc-text-muted); font-weight: 600; text-decoration-thickness: 1px; }
.dose-compare em { margin-left: auto; font-style: normal; font-size: 11px; font-weight: 600; color: var(--mc-text-muted); }
.dose-impact { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; margin-top: 10px; }
.dose-imp { min-width: 0; padding: 8px; border-radius: 12px; border: 1px solid var(--mc-border); background: var(--mc-surface-2); }
.dose-imp b { display: block; font-size: 16px; line-height: 1.15; color: var(--mc-text); overflow-wrap: anywhere; }
.dose-imp span { display: block; margin-top: 2px; font-size: 11px; line-height: 1.35; color: var(--mc-text-muted); }
.dose-imp.warn b { color: var(--mc-warning); }
.dose-imp.ok b { color: var(--mc-primary-strong); }
.dose-imp.bad b { color: var(--mc-danger); }
.dose-recalc { margin-top: 6px; display: flex; align-items: center; gap: 5px; font-size: 11px; color: var(--mc-text-muted); }
.dose-recalc svg { animation: dose-spin 1.1s linear infinite; }
@keyframes dose-spin { to { transform: rotate(360deg); } }
.dose-sec { margin-top: 14px; }
.dose-sec-t { font-size: 12px; font-weight: 600; color: var(--mc-text-muted); margin-bottom: 6px; }
.dose-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.dose-chip {
  display: inline-flex; align-items: center; gap: 5px; min-height: 34px; padding: 0 11px;
  border-radius: 999px; border: 1px solid var(--mc-border); background: var(--mc-surface);
  font-size: 12px; font-weight: 650; color: var(--mc-text-muted); white-space: nowrap;
}
.dose-chip b {
  min-width: 15px; padding: 0 4px; border-radius: 999px; background: var(--mc-surface-2); color: var(--mc-text);
  font-size: 10.5px; font-weight: 700; line-height: 15px; text-align: center;
}
.dose-chip.on { border-color: var(--mc-primary); background: var(--mc-primary-soft); color: var(--mc-primary-strong); }
.dose-chip.on b { background: var(--mc-primary); color: var(--mc-surface); }
.dose-chip:disabled { opacity: .55; }
.dose-custom { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 8px; margin-top: 10px; }
.dose-custom .field { margin-bottom: 0; min-width: 0; }
.dose-custom .field > label { font-size: 11px; }
.dose-warn { margin-top: 8px; font-size: 11px; color: var(--mc-warning); }
.dose-excl { margin: 10px 0 0; padding: 0; list-style: none; font-size: 11px; line-height: 1.75; color: var(--mc-text-muted); }
.dose-excl li::before { content: '· '; color: var(--mc-primary); }
.dose-note { margin-top: 10px; padding: 9px 10px; border-radius: 12px; background: var(--mc-info-soft); color: var(--mc-text); font-size: 12px; line-height: 1.6; }
.dose-note.bad { background: var(--mc-danger-soft); }
.dose-note b { font-weight: 700; }
/* 紧凑按钮：手机端 38px 高、13px 字号，两个按钮平分一行 */
.dose-actions { display: flex; gap: 8px; margin-top: 14px; }
.dose-actions .btn { flex: 1 1 0; min-width: 0; min-height: 38px; padding: 0 10px; font-size: 13px; }
.dose-note-foot { margin-top: 10px; font-size: 11px; line-height: 1.6; text-align: center; color: var(--mc-text-muted); }
@media (min-width: 760px) {
  .dose-mask { align-items: center; padding: 24px; }
  .dose-sheet { border-radius: 18px; max-height: 92dvh; padding: 18px 20px 20px; }
  .dose-h { font-size: 17px; }
  .dose-actions .btn { min-height: 40px; }
}
</style>
