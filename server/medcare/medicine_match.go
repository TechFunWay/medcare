package medcare

import (
    "fmt"
    "math"
    "regexp"
    "strconv"
    "strings"
)

// 识别入库的药品匹配：精确同名之外再给一层模糊匹配，
// 缴费单上的「人免疫球蛋白（筋丙）[300mg]」这类带括号/规格的名称，
// 应能对上库里的「人免疫球蛋白」，而不是每次都新建档案（2026-11-28 用户反馈）。

var medBracketRe = regexp.MustCompile(`（[^（）]*）|\([^()]*\)|【[^【】]*】|\[[^\[\]]*\]|〔[^〔〕]*〕`)
var medSpecRe = regexp.MustCompile(`\d+(\.\d+)?\s*(mg|mcg|μg|ug|g|ml|iu|u|克|毫克|微克|毫升|单位|国际单位|片|粒|袋|支|瓶|盒|丸|贴|喷|滴|枚)`)

// stripMedicineDecorations 去掉名称里的括号段与规格片段，只留药名主干。
func stripMedicineDecorations(s string) string {
    s = strings.ToLower(strings.Join(strings.Fields(s), ""))
    // 反复去括号：括号可能嵌套或并列（如「A（B）[C]」）。
    for {
        next := medBracketRe.ReplaceAllString(s, "")
        if next == s {
            break
        }
        s = next
    }
    s = medSpecRe.ReplaceAllString(s, "")
    // 规格常与药名以 */×/x/· 相连，剥离后收尾再清一次残留分隔符。
    s = strings.Trim(s, "*/×x·.-— ")
    return strings.TrimSpace(s)
}

// 包装换算：缴费单常按「盒/瓶」记数量，库存按「粒/支」记单位（2026-11-28 用户反馈
// 「2 盒 0.3g*24粒」被识别成 2 粒）。以下解析每包装含量并把单据数量换算成库存单位数量。

var medCountRe = regexp.MustCompile("(\\d+(?:\\.\\d+)?)\\s*(粒|片|胶囊|袋|支|瓶|丸|贴|喷|塞|板|盒|次)")

// packCountPerOuter 从规格 / 包装规格里解析每个外包装里有多少个内单位：
// 「0.3g*24粒」→24、「10粒*2板」→20、「24粒/盒」→24、「5g*6袋」→6（内单位为袋时）。
// 解析不出内单位数量就返回 0。板数参与相乘；盒/瓶这类外包装词不参与。
func packCountPerOuter(spec, packageSpec, innerUnit string) float64 {
    innerUnit = strings.TrimSpace(innerUnit)
    if innerUnit == "" {
        return 0
    }
    for _, raw := range []string{packageSpec, spec} {
        s := strings.ToLower(strings.Join(strings.Fields(raw), ""))
        if s == "" {
            continue
        }
        if pairs := medCountRe.FindAllStringSubmatch(s, -1); len(pairs) > 0 {
            var inner float64
            boards := 1.0
            for _, p := range pairs {
                v, err := strconv.ParseFloat(p[1], 64)
                if err != nil {
                    continue
                }
                switch p[2] {
                case innerUnit:
                    if inner == 0 {
                        inner = v
                    }
                case "板":
                    if innerUnit != "板" {
                        boards *= v
                    }
                }
            }
            if inner > 0 {
                return inner * boards
            }
        }
    }
    return 0
}

// convertPackQuantity 把单据数量从外包装单位换算成库存单位数量。
// 返回（换算后数量，换算说明）；outer 与 inner 相同或解析不出含量时 ok=false，调用方应提示人工核对。
func convertPackQuantity(qty float64, outerUnit, innerUnit, spec, packageSpec string) (float64, string, bool) {
    outerUnit = strings.TrimSpace(outerUnit)
    innerUnit = strings.TrimSpace(innerUnit)
    if qty <= 0 || outerUnit == "" || innerUnit == "" || outerUnit == innerUnit {
        return qty, "", false
    }
    per := packCountPerOuter(spec, packageSpec, innerUnit)
    if per <= 0 {
        return qty, "", false
    }
    total := qty * per
    if math.Trunc(total) == total {
        total = math.Trunc(total)
    } else {
        total = math.Round(total*100) / 100
    }
    note := fmt.Sprintf("已按单据 %g %s × %g%s/%s 换算", qty, outerUnit, per, innerUnit, outerUnit)
    return total, note, true
}

// medicineMatchCandidate 是一条候选：分数越高越像，why 用于界面说明依据。
type medicineMatchCandidate struct {
    Medicine Medicine
    Score    int
    Why      string
}

// matchMedicineCandidates 对一页药品做打分匹配：
// 100 精确同名 / 96 别名命中 / 90 去括号与规格后相等 / 80+ 包含关系（主干不少于 3 字）。
// 规格一致加 5 分，用于同名多条时优先规格相同的档案。
func matchMedicineCandidates(list []Medicine, name, spec string) []medicineMatchCandidate {
    norm := normalizeMedicineName(name)
    if norm == "" {
        return nil
    }
    core := stripMedicineDecorations(name)
    normSpec := normalizeMedicineName(spec)
    var out []medicineMatchCandidate
    for _, m := range list {
        if m.ArchivedAt != nil {
            continue
        }
        score := 0
        why := ""
        switch {
        case normalizeMedicineName(m.Name) == norm:
            score, why = 100, "同名"
        default:
            for _, alias := range decodeJSONStrings(m.Aliases) {
                if normalizeMedicineName(alias) == norm {
                    score, why = 96, "别名相同"
                    break
                }
            }
            if score == 0 && core != "" && stripMedicineDecorations(m.Name) == core {
                score, why = 90, "忽略括号与规格后同名"
            }
            if score == 0 && core != "" {
                mc := stripMedicineDecorations(m.Name)
                if mc != "" && len([]rune(mc)) >= 3 && len([]rune(core)) >= 3 {
                    if strings.Contains(core, mc) || strings.Contains(mc, core) {
                        shorter, longer := len([]rune(mc)), len([]rune(core))
                        if shorter > longer {
                            shorter, longer = longer, shorter
                        }
                        score, why = 80+(5*shorter/longer), "名称包含"
                    }
                }
            }
        }
        if score == 0 {
            continue
        }
        if normSpec != "" && normalizeMedicineName(m.Spec) == normSpec {
            score += 5
            if why != "同名" {
                why += " · 规格一致"
            }
        }
        out = append(out, medicineMatchCandidate{Medicine: m, Score: score, Why: why})
    }
    // 分数从高到低；同分按名称短（更主干）优先，稳定输出。
    for i := 1; i < len(out); i++ {
        for j := i; j > 0; j-- {
            a, b := out[j], out[j-1]
            if a.Score > b.Score || (a.Score == b.Score && len([]rune(a.Medicine.Name)) < len([]rune(b.Medicine.Name))) {
                out[j], out[j-1] = b, a
                continue
            }
            break
        }
    }
    return out
}

// matchMedicineAuto 是确认导入时的自动归并：
// 先精确同名（与旧行为一致），落空再取模糊最高分——
// 只接受 ≥85 且没有同分对手的唯一候选，模糊就宁可新建也不悄悄并错档案。
func matchMedicineAuto(list []Medicine, name, spec string) (Medicine, bool) {
    if m, ok := matchMedicineInList(list, name, spec); ok {
        return m, true
    }
    cands := matchMedicineCandidates(list, name, spec)
    if len(cands) == 0 {
        return Medicine{}, false
    }
    top := cands[0]
    if top.Score >= 90 || (top.Score >= 85 && (len(cands) == 1 || cands[1].Score < top.Score)) {
        return top.Medicine, true
    }
    return Medicine{}, false
}

// decodeJSONStrings 解析 []string 的 JSON 存储；解析失败按空处理。
func decodeJSONStrings(raw string) []string {
    var out []string
    if strings.TrimSpace(raw) == "" {
        return out
    }
    _ = decodeJSON(raw, &out)
    return out
}
