// 剂量更正历史出库（REQ-MEDCARE-20261212-001）的展示与交互助手。
//
// 铁律：条数、数量、库存、欠账一律取后端 preview / 记录里的字段，这里只做格式化与拼句，
// 绝不自己估算——前端算出来的数字与后端重算的结果对不上，就是账实不符的来源。
import { ref } from 'vue'
import { doseFixApi, type DoseFixPreview, type DoseFixRecord } from '../api/medcare'

/** 数量展示：整数不带小数点，小数最多三位；负库存写成 −78（弹窗里跟着静态稿的写法）。 */
export function formatQty(value?: number | null): string {
  const n = Number(value || 0)
  if (!Number.isFinite(n)) return '0'
  const r = Math.round(n * 1000) / 1000
  return r < 0 ? '−' + Math.abs(r) : String(r)
}

/** 库存/余量展示：负数读成「欠 X 粒」，比裸负号好懂（批次、药品、流水共用）。 */
export function formatStockWithDebt(value?: number | null, unit = ''): string {
  const n = Number(value || 0)
  const abs = formatQty(Math.abs(n))
  const tail = unit ? ' ' + unit : ''
  return n < 0 ? `欠 ${abs}${tail}` : `${abs}${tail}`
}

/**
 * 保存 / 调整成功后的提示：「计划已保存，已更正 124 条历史出库，库存 218 → 94 粒」；
 * 还欠着药再补一句「其中欠 78 粒，下次入库自动补平」。数字与单位全部取自后端返回的更正记录。
 */
export function doseFixDoneToast(fix: DoseFixRecord, prefix = '计划已保存'): string {
  const unit = fix.unit || ''
  let text = `${prefix}，已更正 ${Number(fix.event_count) || 0} 条历史出库，库存 ${formatQty(fix.stock_before)} → ${formatQty(fix.stock_after)} ${unit}`.trimEnd()
  if (Number(fix.debt || 0) > 0) text += `，其中欠 ${formatQty(fix.debt)} ${unit}，下次入库自动补平`.trimEnd()
  return text + '。'
}

/** 计划详情「调整记录」一行：「2026-10-08 ~ 2026-12-12 剂量 1 → 2 粒，更正 124 条，库存 218 → 94（欠 78）」。 */
export function doseFixSummary(record: DoseFixRecord): string {
  const range = record.date_to && record.date_to !== record.date_from ? `${record.date_from} ~ ${record.date_to}` : record.date_from
  const dose = `剂量 ${formatQty(record.dose_before_amount)} → ${formatQty(record.dose_after_amount)} ${record.dose_after_unit || record.unit || ''}`
  const stock = `库存 ${formatQty(record.stock_before)} → ${formatQty(record.stock_after)}`
  const debt = Number(record.debt || 0) > 0 ? `（欠 ${formatQty(record.debt)} ${record.unit || ''}）` : ''
  return `${range} ${dose}，更正 ${Number(record.event_count) || 0} 条，${stock}${debt}`.trim()
}

export const DOSE_FIX_PREVIEW_FAILED_TOAST = '未能预览历史影响，已只改未来'
export const DOSE_FIX_UNIT_CHANGED_TOAST = '剂量单位变了，历史出库不自动更正，请到药品库存手动盘点'
export const DOSE_FIX_SCOPE_FAILED_TOAST = '这个范围的影响没算出来，已退回上一个范围，可重选或点「只改未来」'

/** 用户在弹窗里做出的决定。none＝不用问（剂量没变 / 没有历史 / 配置 never / 换了药）。 */
export type DoseFixDecision = 'correct' | 'keep_future' | 'abort' | 'unit_changed' | 'none'

/** preview.reason 的中文解释（后端不弹窗时用它说明为什么没问） */
export const DOSE_FIX_REASON_TEXT: Record<string, string> = {
  permission: '更正历史出库会改动药品库存，需要「药品与库存 · 修改」权限，本次已只改未来',
  config_never: '设置里已关掉「改剂量时询问是否更正历史」，本次只改未来',
  dose_unchanged: '每次剂量没变，历史出库不用更正',
  unit_changed: DOSE_FIX_UNIT_CHANGED_TOAST,
  no_history: '这个时间段里没有已出库的记录，不用更正',
  medicine_changed: '这次保存把计划换到了别的药品，历史出库仍挂在旧药上，不自动更正',
  too_many: '待更正的记录超过单次上限，请缩小时间范围',
}

export interface DoseCorrectionPayload {
  action: 'correct' | 'keep_future'
  scope?: string
  date_from?: string
  date_to?: string
}

/** 后端错误码：2007 版本冲突（刷新重试）、2020 超单次上限、2021 记录又被改过、2022 欠账批次需确认。 */
export const DOSE_FIX_ERR_VERSION_CONFLICT = 2007
export const DOSE_FIX_ERR_TOO_MANY = 2020
export const DOSE_FIX_ERR_NOT_REVERTIBLE = 2021
export const DOSE_FIX_ERR_DEBT_CONFIRM = 2022

/** 取后端原文：撤销 / 更正失败时必须把服务端原因原样显示，不能退化成「操作失败」。 */
export function doseFixErrorMessage(e: any, fallback = '操作失败'): string {
  return String(e?.response?.data?.message || fallback)
}
export function doseFixErrorCode(e: any): number {
  return Number(e?.response?.data?.code || 0)
}

/**
 * 剂量更正弹窗的一条完整交互流程（编辑计划保存 / 调整 → 从今往后共用）。
 *
 * 口径：
 * - ask() 先请求 preview；只有 prompt_required=true 才打开弹窗（reason=too_many 也开，让用户缩小范围）；
 * - 带 medicine_id 预览：这次保存同时换了药时后端返回 reason=medicine_changed，不弹窗、只改未来；
 * - preview 请求失败（网络 / 5xx / 403）不阻断保存：按 keep_future 提交并提示；
 * - 弹窗被关闭＝abort：调用方必须中止本次保存，不发 PUT、不发 adjust；
 * - 更正提交时把 preview 的 date_from/date_to 原样带回（后端按用户确认过的那段区间执行）。
 */
export function useDoseFixFlow(deps: {
  bookId: () => number | null | undefined
  planId: () => number
  /** 用户改后的新剂量与新药品；数字与条数一律以后端返回为准 */
  dose: () => { amount: number; unit: string; medicineId?: number }
  toast: (message: string, type?: 'success' | 'error' | 'info', durationMs?: number) => void
}) {
  const open = ref(false)
  const preview = ref<DoseFixPreview | null>(null)
  const loading = ref(false)
  const saving = ref(false)
  const choice = ref<{ scope: string; date_from: string; date_to: string }>({ scope: 'plan', date_from: '', date_to: '' })
  let resolve: ((v: DoseFixDecision) => void) | null = null
  // 竞态保护：连点两个范围 chip 时，只有最后一次请求的结果可以上屏。
  let seq = 0

  function settle(value: DoseFixDecision, keepOpen = false) {
    if (!keepOpen) open.value = false
    const done = resolve
    resolve = null
    done?.(value)
  }

  async function fetchPreview(scope: string, dateFrom: string, dateTo: string): Promise<DoseFixPreview | null> {
    const bookId = deps.bookId()
    const planId = deps.planId()
    if (!bookId || !planId) return null
    const dose = deps.dose()
    const my = ++seq
    loading.value = true
    try {
      const res = await doseFixApi.preview(bookId, planId, {
        dose_amount: dose.amount,
        dose_unit: dose.unit,
        ...(dose.medicineId ? { medicine_id: dose.medicineId } : {}),
        scope,
        ...(scope === 'custom' ? { date_from: dateFrom, date_to: dateTo } : {}),
      })
      if (my !== seq) return null
      return (res.data?.data || null) as DoseFixPreview | null
    } catch {
      if (my !== seq) return null
      // 失败原因（无权限 / 服务器错误 / 断网）统一交给调用方兜底，不自己编数字。
      return null
    } finally {
      if (my === seq) loading.value = false
    }
  }

  /** 保存前问一次：返回用户的决定 + 该带上的 dose_correction + 后端不弹窗时的原因 */
  async function ask(): Promise<{ decision: DoseFixDecision; payload: DoseCorrectionPayload | null; reason: string }> {
    choice.value = { scope: 'plan', date_from: '', date_to: '' }
    const first = await fetchPreview('plan', '', '')
    if (!first) {
      // 不阻断保存；提示交给调用方在保存成功后一起说，免得两条 toast 相互盖掉
      return { decision: 'keep_future', payload: { action: 'keep_future' }, reason: 'preview_failed' }
    }
    // 单位变化 / 换药 / 无历史 / 无权限 / 配置 never：不弹窗，正常保存并说明原因
    if (!first.prompt_required && first.reason !== 'too_many') {
      // 原因文案交给调用方在保存成功之后提示（toast 只有一条，且必须对应真实结果）
      return { decision: first.reason === 'unit_changed' ? 'unit_changed' : 'none', payload: null, reason: first.reason || '' }
    }
    preview.value = first
    choice.value = { scope: first.scope || 'plan', date_from: first.date_from || '', date_to: first.date_to || '' }
    open.value = true
    const decision = await new Promise<DoseFixDecision>((done) => { resolve = done })
    if (decision === 'correct') {
      const c = choice.value
      return { decision, payload: { action: 'correct', scope: c.scope, date_from: c.date_from, date_to: c.date_to }, reason: '' }
    }
    if (decision === 'keep_future') return { decision, payload: { action: 'keep_future' }, reason: '' }
    return { decision, payload: null, reason: '' }
  }

  function close() { preview.value = null; saving.value = false; open.value = false; resolve = null }
  function onClose() { settle('abort') }
  function onKeepFuture() { settle('keep_future', true) }
  function onCorrect(scope: string, dateFrom: string, dateTo: string) {
    const p = preview.value
    // 一律回传 preview 算好的区间（后端 req.UseRange）：用户「看过并确认过」的就是这段，
    // 同一次保存里顺手改了疗程起止日也不会把更正范围静默扩大。
    choice.value = {
      scope,
      date_from: p?.date_from || (scope === 'custom' ? dateFrom : ''),
      date_to: p?.date_to || (scope === 'custom' ? dateTo : ''),
    }
    settle('correct', true)
  }
  async function onScopeChange(scope: string, dateFrom: string, dateTo: string) {
    const last = preview.value
    const next = await fetchPreview(scope, dateFrom, dateTo)
    if (!next) {
      deps.toast(DOSE_FIX_SCOPE_FAILED_TOAST, 'error', 5000)
      // 换新对象触发父级 watch：把范围退回上一次真正算出来的区间，
      // 否则用户会看到「新范围的 chips + 旧范围的数字」这种错位组合去点更正。
      if (last) preview.value = { ...last }
      return
    }
    preview.value = next
    choice.value = { scope: next.scope || scope, date_from: next.date_from || '', date_to: next.date_to || '' }
  }

  return { open, preview, loading, saving, choice, ask, close, onClose, onKeepFuture, onCorrect, onScopeChange }
}

/** 事件流水 / 出库流水的「已更正」判定：后端只在真的改写过时打标，撤销后清空。 */
export function isDoseCorrected(row?: { dose_corrected_at?: string; corrected_at?: string } | null): boolean {
  return !!(row && (row.dose_corrected_at || row.corrected_at))
}
