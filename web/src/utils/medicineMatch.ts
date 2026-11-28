// 识别入库的药品名匹配（与后端 medicine_match.go 同口径）：
// 精确同名之外，去括号 / 去规格 / 别名 / 包含关系给候选，避免缴费单识别全走新建。
import type { Medicine } from '../api/medcare'

export interface MedicineMatchCandidate { med: Medicine; score: number; why: string }

const BRACKET_RE = /（[^（）]*）|\([^()]*\)|【[^【】]*】|\[[^\[\]]*\]|〔[^〔〕]*〕/g
const SPEC_RE = /\d+(\.\d+)?\s*(mg|mcg|μg|ug|g|ml|iu|u|克|毫克|微克|毫升|单位|国际单位|片|粒|袋|支|瓶|盒|丸|贴|喷|滴|枚)/g

function norm(s: string): string { return (s || '').toLowerCase().replace(/\s+/g, '') }

export function stripDecorations(s: string): string {
  let v = norm(s)
  for (let i = 0; i < 5; i++) { const next = v.replace(BRACKET_RE, ''); if (next === v) break; v = next }
  v = v.replace(SPEC_RE, '')
  // 规格常与药名以 */×/· 相连，剥离后收尾再清一次残留分隔符。
  v = v.replace(/[*/×·.\-—]+$/g, '')
  return v.trim()
}

// aliasesOf：兼容 aliases 为数组 / JSON 字符串两种来源。
function aliasesOf(m: Medicine): string[] {
  const raw: unknown = (m as any).aliases
  if (Array.isArray(raw)) return raw.map(String)
  if (typeof raw === 'string' && raw.trim()) {
    try { const p = JSON.parse(raw); return Array.isArray(p) ? p.map(String) : [] } catch { return [] }
  }
  return []
}

export function matchMedicineCandidates(name: string, spec: string, list: Medicine[]): MedicineMatchCandidate[] {
  const n = norm(name)
  if (!n) return []
  const core = stripDecorations(name)
  const ns = norm(spec)
  const out: MedicineMatchCandidate[] = []
  for (const m of list || []) {
    if ((m as any).archived_at) continue
    let score = 0
    let why = ''
    if (norm(m.name) === n) { score = 100; why = '同名' }
    else if (aliasesOf(m).some((a) => norm(a) === n)) { score = 96; why = '别名相同' }
    else if (core && stripDecorations(m.name) === core) { score = 90; why = '忽略括号与规格后相等' }
    else if (core) {
      const mc = stripDecorations(m.name)
      if (mc && mc.length >= 3 && core.length >= 3 && (core.includes(mc) || mc.includes(core))) {
        const shorter = Math.min(mc.length, core.length)
        const longer = Math.max(mc.length, core.length)
        score = 80 + Math.floor((5 * shorter) / longer); why = '名称包含'
      }
    }
    if (!score) continue
    if (ns && norm(m.spec || '') === ns) { score += 5; if (why !== '同名') why += ' · 规格一致' }
    out.push({ med: m, score, why })
  }
  out.sort((a, b) => b.score - a.score || a.med.name.length - b.med.name.length)
  return out
}

// ===== 包装数量换算（与后端 medicine_match.go 的 packCountPerOuter/convertPackQuantity 同口径）=====
// 缴费单数量按「盒」，库存单位按「粒」：0.3g*24粒 × 2盒 = 48粒（2026-11-28 用户反馈识别数量不换算）。
const COUNT_RE = /(\d+(?:\.\d+)?)\s*(粒|片|胶囊|袋|支|瓶|丸|贴|喷|塞|板|盒|次)/g

// packCountPerOuter：从规格 / 包装规格解析每个外包装含多少个内单位；解析不出返回 0。
// 「0.3g*24粒」→24、「10粒*2板」→20、「20mg+12粒/板*2板/盒」→24；盒/瓶不充当倍数。
export function packCountPerOuter(spec: string, packageSpec: string, innerUnit: string): number {
  const inner = String(innerUnit || '').trim()
  if (!inner) return 0
  for (const raw of [packageSpec, spec]) {
    const s = norm(String(raw || ''))
    if (!s) continue
    let found = false
    let n = 0
    let num = 1
    for (const m of s.matchAll(COUNT_RE)) {
      const v = Number(m[1])
      if (!Number.isFinite(v) || v <= 0) continue
      if (m[2] === inner) { if (!found) { n = v; found = true } }
      else if (m[2] === '板' && inner !== '板') num *= v
    }
    if (found) return n * num
  }
  return 0
}

export interface PackConvert { quantity: number; note: string; warn: string }

// convertPackQuantity：把单据数量从外包装单位换算成库存单位数量。
// 一致或无法判断时原样返回；解析不出每盒含量时给出 warn 提示人工核对。
export function convertPackQuantity(qty: number, outerUnit: string, innerUnit: string, spec: string, packageSpec: string): PackConvert {
  const outer = String(outerUnit || '').trim()
  const inner = String(innerUnit || '').trim()
  const q = Number(qty) || 0
  if (!outer || !inner || outer === inner) return { quantity: q, note: '', warn: '' }
  const per = packCountPerOuter(spec, packageSpec, inner)
  if (per > 0 && q > 0) {
    const total = Math.round(q * per * 100) / 100
    return { quantity: total, note: '已按单据 ' + q + ' ' + outer + ' × ' + per + inner + '/' + outer + ' 换算', warn: '' }
  }
  return { quantity: q, note: '', warn: '单据数量是 ' + q + ' ' + outer + '，库存单位是 ' + inner + '，从规格看不出每' + outer + '装多少，请人工核对入库数量' }
}

// bestMedicineMatch：给核对表单选「唯一高可信候选」——与后端自动归并同一门槛：
// ≥90 直接采纳；85~89 必须没有同分对手。达不到就保持新建，避免悄悄并错档案。
export function bestMedicineMatch(name: string, spec: string, list: Medicine[]): MedicineMatchCandidate | null {
  const cands = matchMedicineCandidates(name, spec, list)
  if (!cands.length) return null
  const top = cands[0]
  if (top.score >= 90) return top
  if (top.score >= 85 && (cands.length === 1 || cands[1].score < top.score)) return top
  return null
}
