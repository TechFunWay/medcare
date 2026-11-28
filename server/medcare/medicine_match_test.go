package medcare

import (
    "encoding/json"
    "strings"
    "testing"
    "time"
)

// 缴费单草稿带数量列单位时，宽松解析层必须原样保留 quantity_unit，供核对页换算。
func TestPrescriptionItemKeepsQuantityUnit(t *testing.T) {
    var item prescriptionItem
    if err := json.Unmarshal([]byte(`{"name":"白芍总苷胶囊","spec":"0.3g*24粒","quantity":2,"quantity_unit":"盒","unit":"粒"}`), &item); err != nil {
        t.Fatal(err)
    }
    if item.Quantity != 2 || item.QuantityUnit != "盒" || item.Unit != "粒" {
        t.Fatalf("数量列单位未保留: %+v", item)
    }
}

func TestStripMedicineDecorations(t *testing.T) {
    cases := map[string]string{
        "人免疫球蛋白（肌丙）[300mg（10%.3ml）]": "人免疫球蛋白",
        "磺达肝癸钠注射液（奇升通）":                "磺达肝癸钠注射液",
        "雌二醇片/雌二醇地屈孕酮片复合包装(芬吗通)":     "雌二醇片/雌二醇地屈孕酮片复合包装",
        "二甲双胍缓释片 0.5g*60片":                "二甲双胍缓释片",
        "黄体酮注射液":                            "黄体酮注射液",
    }
    for in, want := range cases {
        got := stripMedicineDecorations(in)
        if got != want {
            t.Fatalf("strip(%q)=%q，期望 %q", in, got, want)
        }
    }
}

func TestMatchMedicineCandidatesFuzzyAndExact(t *testing.T) {
    list := []Medicine{
        {ID: 1, BookID: 1, Name: "人免疫球蛋白", Unit: "支", StockQuantity: 8},
        {ID: 2, BookID: 1, Name: "门冬胰岛素注射液", Unit: "支"},
        {ID: 3, BookID: 1, Name: "阿司匹林", Unit: "片"},
    }
    list[2].Aliases = encodeJSON([]string{"乙酰水杨酸"})
    archived := time.Now()
    list = append(list, Medicine{ID: 4, BookID: 1, Name: "人免疫球蛋白", Unit: "支", ArchivedAt: &archived})

    cands := matchMedicineCandidates(list, "人免疫球蛋白（筋丙）[300mg]", "")
    if len(cands) == 0 || cands[0].Medicine.ID != 1 {
        t.Fatalf("模糊候选应命中人免疫球蛋白档案: %+v", cands)
    }
    for _, c := range cands {
        if c.Medicine.ID == 4 {
            t.Fatalf("归档药品不应作为候选: %+v", c)
        }
    }

    alias := matchMedicineCandidates(list, "乙酰水杨酸", "")
    if len(alias) == 0 || alias[0].Medicine.ID != 3 || !strings.Contains(alias[0].Why, "别名") {
        t.Fatalf("别名应命中候选: %+v", alias)
    }

    none := matchMedicineCandidates(list, "布洛芬混悬液", "")
    if len(none) != 0 {
        t.Fatalf("无关药品不应有候选: %+v", none)
    }
}

func TestPackCountPerOuter(t *testing.T) {
    cases := []struct {
        spec, packageSpec, inner string
        want                     float64
    }{
        {"0.3g*24粒", "", "粒", 24},
        {"0.3g*24粒", "", "盒", 0},
        {"5mg*6袋", "", "袋", 6},
        {"10粒*2板", "", "粒", 20},
        {"20mg", "12粒/板*2板/盒", "粒", 24},
        {"24片/盒", "", "片", 24},
        {"5ml:5mg", "", "支", 0},
    }
    for _, c := range cases {
        if got := packCountPerOuter(c.spec, c.packageSpec, c.inner); got != c.want {
            t.Fatalf("packCount(%q,%q,%q)=%v，期望 %v", c.spec, c.packageSpec, c.inner, got, c.want)
        }
    }
}

func TestConvertPackQuantity(t *testing.T) {
    // 白芍总苷胶囊：单据 2 盒 × 24粒/盒 → 48 粒。
    got, note, ok := convertPackQuantity(2, "盒", "粒", "0.3g*24粒", "")
    if !ok || got != 48 || !strings.Contains(note, "24粒/盒") {
        t.Fatalf("2 盒应换算为 48 粒: got=%v note=%q ok=%v", got, note, ok)
    }
    // 单位一致不动。
    if _, _, ok := convertPackQuantity(8, "支", "支", "20mg", ""); ok {
        t.Fatal("同单位不应触发换算")
    }
    // 规格解析不出每盒含量时返回 false，由界面提示人工核对。
    if q, _, ok := convertPackQuantity(2, "盒", "丸", "0.3g*24粒", ""); ok || q != 2 {
        t.Fatalf("内单位丸对不上规格时应放弃换算: q=%v ok=%v", q, ok)
    }
    // 10粒*2板：3 盒 → 60 粒。
    if q, _, ok := convertPackQuantity(3, "盒", "粒", "10粒*2板", ""); !ok || q != 60 {
        t.Fatalf("双板包装应相乘: q=%v ok=%v", q, ok)
    }
}

func TestMatchMedicineAutoRules(t *testing.T) {
    list := []Medicine{
        {ID: 1, BookID: 1, Name: "人免疫球蛋白", Unit: "支"},
        {ID: 2, BookID: 1, Name: "葡萄糖注射液", Spec: "5% 250ml", Unit: "袋"},
        {ID: 3, BookID: 1, Name: "葡萄糖注射液", Spec: "5% 500ml", Unit: "袋"},
        {ID: 4, BookID: 1, Name: "氯化钠注射液", Unit: "袋"},
    }
    if m, ok := matchMedicineAuto(list, "人免疫球蛋白（筋丙）", ""); !ok || m.ID != 1 {
        t.Fatalf("去括号唯一命中应自动合并: %+v ok=%v", m, ok)
    }
    // 同名两条、规格不同且单据规格能对上：走精确同名 + 规格优先。
    if m, ok := matchMedicineAuto(list, "葡萄糖注射液", "5% 500ml"); !ok || m.ID != 3 {
        t.Fatalf("同名多条应按规格挑: %+v ok=%v", m, ok)
    }
    // 「葡萄糖/氯化钠」这类包含关系歧义：两边都含主干，得分打平 → 不自动合并。
    if _, ok := matchMedicineAuto(list, "糖钠", ""); ok {
        t.Fatalf("歧义候选不应自动合并")
    }
    if _, ok := matchMedicineAuto(list, "维生素C片", ""); ok {
        t.Fatalf("无候选时应走新建")
    }
}
