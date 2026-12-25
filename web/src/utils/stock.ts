// 出入库相关的公共文案与颜色，详情页、全局明细页、识别导入共用。
import { localDate } from './date'
export const STOCK_CHANNEL_OPTIONS = [
  { value: 'pharmacy', label: '药店购买' },
  { value: 'hospital', label: '医院开具' },
  { value: 'other', label: '其他' },
]

export function channelLabel(code?: string): string {
  switch (code) {
    case 'pharmacy': return '药店购买'
    case 'hospital': return '医院开具'
    case 'other': return '其他'
    default: return '未标注'
  }
}

export function entrySourceLabel(code?: string): string {
  switch (code) {
    case 'manual': return '手动录入'
    case 'box': return '药盒识别'
    case 'receipt': return '缴费单识别'
    case 'prescription': return '处方识别'
    case 'completion': return '完成用药'
    case 'return': return '撤销退回'
    case 'adjust': return '库存调整'
    case 'waste': return '丢弃报损'
    case 'stocktake': return '盘点'
    default: return '手工记录'
  }
}

export function movementTypeLabel(type: string): string {
  switch (type) {
    case 'in': return '入库'
    case 'out': return '用药扣减'
    case 'return': return '撤销退回'
    case 'adjust': return '库存调整'
    case 'waste': return '丢弃报损'
    default: return '变动'
  }
}

/**
 * 数量读法：负数是「剂量更正」补扣出来的欠账（AGENTS 规则 5 的唯一例外），
 * 读成「欠 78 粒」而不是裸负号，用户才知道那是欠药不是显示错了。
 */
export function qtyText(value?: number | null, unit = ''): string {
  const n = Number(value || 0)
  const abs = Math.round(Math.abs(n) * 1000) / 1000
  const tail = unit ? ' ' + unit : ''
  return n < 0 ? `欠 ${abs}${tail}` : `${abs}${tail}`
}

/** 批次「剩余 / 入库总量」一格：负剩余读成欠账 */
export function batchQtyText(remaining?: number | null, initial?: number | null, unit = ''): string {
  const n = Number(remaining || 0)
  const init = Math.round(Number(initial || 0) * 1000) / 1000
  const tail = unit ? ' ' + unit : ''
  return n < 0 ? `欠 ${Math.round(Math.abs(n) * 1000) / 1000} / ${init}${tail}` : `${n} / ${init}${tail}`
}

/** 流水「余 X」一格：余量被剂量更正压成负数时读成「欠 X」，不出现「余 欠 78」这种怪话 */
export function remainderText(value?: number | null, unit = ''): string {
  const n = Number(value || 0)
  return n < 0 ? qtyText(n, unit) : `余 ${qtyText(n, unit)}`
}

export function movementBadge(type: string): string {
  switch (type) {
    case 'in': return 'done'
    case 'out': return 'missed'
    case 'return': return 'done'
    case 'waste': return 'warn'
    default: return 'pending'
  }
}
// 手动入库的表单草稿：详情页与库存页共用同一套字段与默认值，避免两处表单不一致。
export interface StockInDraft {
  channel: string
  packages: number
  units_per_package: number
  quantity: number
  batch_no: string
  expiry_date: string
  supplier: string
  note: string
}

/** 批号默认值：当前北京时间日期，格式 YYYYMMDD（例如 20261219）。 */
export function defaultBatchNo(d: Date = new Date()): string {
  return localDate(d).replace(/-/g, '')
}

export function emptyStockInDraft(): StockInDraft {
  return { channel: 'pharmacy', packages: 0, units_per_package: 0, quantity: 0, batch_no: defaultBatchNo(), expiry_date: '', supplier: '', note: '' }
}

// 实际入库数量：优先直接填写的数量，否则用「包装数 × 每包装含量」。
export function stockInQuantity(d: StockInDraft): number {
  const q = Number(d.quantity) || 0
  if (q > 0) return q
  const p = Number(d.packages) || 0
  const u = Number(d.units_per_package) || 0
  return p > 0 && u > 0 ? Math.round(p * u * 1000) / 1000 : 0
}
export interface StockOutDraft { quantity: number; channel: string; reason: string }
export function emptyStockOutDraft(): StockOutDraft { return { quantity: 0, channel: 'other', reason: '' } }

export interface StocktakeDraft { target_quantity: number; reason: string }
export function emptyStocktakeDraft(current = 0): StocktakeDraft { return { target_quantity: current, reason: '' } }

// 计划用量与够用天数：库存页徽标、药品列表、详情页共用一份口径，避免各页文案漂移。
export function formatUse(value?: number): string {
  const n = Number(value || 0)
  return Number.isInteger(n) ? String(n) : String(Math.round(n * 100) / 100)
}
export function supplyLabel(m: { supply_days?: number | null }): string {
  if (m.supply_days === undefined || m.supply_days === null) return '暂无用量计划'
  const days = Number(m.supply_days)
  if (days <= 0) return '约够 0 天'
  if (days < 1) return '不足 1 天'
  return '约够 ' + (Math.round(days * 10) / 10) + ' 天'
}
export function supplyTitle(m: { supply_days?: number | null; daily_use?: number; seven_day_use?: number; unit: string }): string {
  if (m.supply_days === undefined || m.supply_days === null) return '暂无进行中的用药计划'
  return '按用药计划估算：日均 ' + formatUse(m.daily_use) + ' ' + m.unit + '，7 天需用 ' + formatUse(m.seven_day_use) + ' ' + m.unit
}
// 够用天数是否告急（<7 天）；无计划不算告急。
export function supplyIsLow(m: { supply_days?: number | null }): boolean {
  return m.supply_days !== undefined && m.supply_days !== null && Number(m.supply_days) < 7
}
