package analytics

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"zhiheng/internal/core"
)

const day = "2026-12-25"

func setup() (Plan, []Source, []Table) {
	spec := core.Spec{Dimensions: []core.Dimension{{Key: "c2", Name: "渠道"}, {Key: "c3", Name: "省份"}}, Metrics: []core.Metric{{Key: "value", Name: "金额", Unit: "元", Agg: "sum", Field: "c5"}}}
	ss := []Source{{Ref: Ref{ID: 10, Version: 20}, Name: "支付", Spec: spec}, {Ref: Ref{ID: 11, Version: 21}, Name: "广告", Spec: spec}}
	p := Plan{Sources: []Ref{ss[0].Ref, ss[1].Ref}, Match: "strict", Design: Design{Title: "测试", From: day, To: day, Metrics: []string{"s1_value", "s2_value"}, Links: []Link{{Name: "渠道", Fields: []string{"c2", "c2"}, Labels: []Rename{{2, "a", "南"}}}}, Formulas: []Formula{{Name: "ROAS", Op: "percent", Left: "s1_value", Right: "s2_value"}, {Name: "差额", Op: "difference", Left: "s1_value", Right: "s2_value"}}}}
	table := func(s string, v1, v2, count int) Table {
		return Table{
			Grain: []core.Row{
				{"business_day": day, "scope_dept": "D运营", "__zh_rows": count, "c2": s, "value": v1},
				{"business_day": day, "scope_dept": "D运营", "__zh_rows": 1, "c2": "北", "value": v2},
			},
			Total: core.Row{"value": v1 + v2},
			Views: map[string][]core.Row{"day": {{"day": day, "value": v1 + v2}}, "k1": {{"c2": "北", "value": v2}, {"c2": s, "value": v1}}},
		}
	}
	return p, ss, []Table{table("南", 60, 20, 3), table("a", 100, 0, 2)}
}
func TestJoinedKeysRemainScopedAndAmountsReconcile(t *testing.T) {
	p, ss, data := setup()
	b, e := Bind(p, ss)
	if e != nil {
		t.Fatal(e)
	}
	got, e := b.Merge(data, true)
	if e != nil {
		t.Fatal(e)
	}
	proof := got.Proof
	if proof.Keys != 2 || proof.Direct != 7 || proof.Multi != 1 || !proof.Full || !slices.Equal(proof.RawRows, []int64{4, 3}) {
		t.Fatal(proof)
	}
	if got.Total["calc1"] != json.Number("80") || got.Total["calc2"] != json.Number("-20") {
		t.Fatal(got.Total)
	}
	for _, r := range got.Views[1] {
		switch r["k1"] {
		case "北":
			if r["calc1"] != nil {
				t.Fatal("zero denominator", r)
			}
		case "南":
			if r["calc1"] != json.Number("60") {
				t.Fatal(r)
			}
		default:
			t.Fatal("untranslated", r)
		}
	}
	if strings.Contains(core.JSON(got), "scope_dept") || strings.Contains(core.JSON(got), "D运营") {
		t.Fatal("internal join field leaked")
	}
	masked, e := b.Merge(data, false)
	if e != nil || masked.Proof.Direct != 0 || !masked.Proof.Hidden || masked.Proof.RawRows != nil {
		t.Fatal(e, masked.Proof)
	}
	data[0].Grain[0]["scope_dept"] = "D不同部门"
	if _, e = b.Merge(data, true); e == nil {
		t.Fatal("cross-department key matched")
	}
	p.Match = "full"
	b, _ = Bind(p, ss)
	partial, e := b.Merge(data, true)
	if e != nil || partial.Proof.Keys != 3 || partial.Proof.Matched != 1 || partial.Total["calc1"] != nil || partial.Total["s1_value"] != 80 {
		t.Fatal(e, partial)
	}
	for _, r := range partial.Views[1] {
		if r["k1"] == "南" && r["calc2"] != nil {
			t.Fatal("partial row did not suppress derived field")
		}
	}
}
func TestNoReaggregationOfNonAdditiveMeasures(t *testing.T) {
	p, ss, data := setup()
	ss[0].Spec.Metrics[0].Agg = "distinct"
	data[0].Total["value"] = 55
	data[0].Views["day"][0]["value"] = 55
	b, e := Bind(p, ss)
	if e != nil {
		t.Fatal(e)
	}
	got, e := b.Merge(data, true)
	if e != nil || got.Total["calc1"] != json.Number("55") || got.Views[0][0]["s1_value"] != 55 {
		t.Fatal(e, got)
	}
	p.Links = append(p.Links, Link{Name: "省份", Fields: []string{"c3", ""}})
	if _, e = Bind(p, ss); e == nil {
		t.Fatal("unsafe roll up of distinct count")
	}
}
func TestLookupAndAmbiguity(t *testing.T) {
	p, ss, data := setup()
	p.Links = append(p.Links, Link{Name: "省份", Fields: []string{"c3", ""}})
	for _, r := range data[0].Grain {
		r["c3"] = "广东"
	}
	b, e := Bind(p, ss)
	if e != nil {
		t.Fatal(e)
	}
	out, e := b.Merge(data, true)
	if e != nil || len(out.Views[2]) != 1 || out.Views[2][0]["k2"] != "广东" || out.Views[2][0]["s2_value"] != json.Number("100") {
		t.Fatal(e, out)
	}
	data[0].Total["value"] = 81
	if _, e = b.Merge(data, true); e == nil {
		t.Fatal("totals changed")
	}
	data[0].Total["value"] = 80
	data[0].Grain = append(data[0].Grain, core.Row{"business_day": day, "scope_dept": "D运营", "__zh_rows": 1, "c2": "南", "c3": "江苏", "value": 12})
	if _, e = b.Merge(data, true); e == nil {
		t.Fatal("ambiguous attribute accepted")
	}
}
func TestInvalidDefinitionsAndKeys(t *testing.T) {
	for name, change := range map[string]func(*Plan, []Source){
		"incomplete mapping": func(p *Plan, s []Source) { p.Links[0].Fields = []string{"c2"} },
		"different units": func(p *Plan, s []Source) {
			s[0].Spec.Metrics = slices.Clone(s[0].Spec.Metrics)
			s[0].Spec.Metrics[0].Unit = "美元"
		},
		"duplicate inputs":    func(p *Plan, s []Source) { s[1] = s[0]; p.Sources[1] = s[0].Ref },
		"arbitrary operation": func(p *Plan, s []Source) { p.Formulas[0].Op = "sql" },
		"unknown":             func(p *Plan, s []Source) { p.Metrics[0] = "s1_secret" },
		"unit confusion":      func(p *Plan, s []Source) { p.Formulas[0].Right = "calc2" },
		"renaming":            func(p *Plan, s []Source) { p.Links[0].Labels = append(p.Links[0].Labels, Rename{2, "b", "南"}) },
		"unknown dim":         func(p *Plan, s []Source) { p.Links[0].Fields[0] = "c8" },
		"no keys":             func(p *Plan, s []Source) { p.Links = nil },
		"unknown chart":       func(p *Plan, s []Source) { p.Charts = []Chart{{"k1", "s1_value", "sql"}} },
		"filter":              func(p *Plan, s []Source) { p.FilterBy = "k5"; p.FilterValue = "A" },
	} {
		p, src, _ := setup()
		change(&p, src)
		if _, e := Bind(p, src); e == nil {
			t.Error(name)
		}
	}
	for _, issue := range []string{"missing", "duplicate", "collision", "date", "empty"} {
		p, ss, data := setup()
		switch issue {
		case "missing":
			data[1].Views["k1"] = data[1].Views["k1"][1:]
		case "duplicate":
			data[1].Grain = append(data[1].Grain, data[1].Grain[0])
		case "collision":
			data[1].Grain[1]["c2"] = "南"
		case "date":
			p.From = "2026-12-24"
		case "empty":
			data[0].Grain[0]["c2"] = ""
		}
		b, e := Bind(p, ss)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = b.Merge(data, true); e == nil {
			t.Error(issue)
		}
	}
}
func TestSmartChartSuitability(t *testing.T) {
	m := core.Metric{Key: "v", Agg: "sum", Unit: "元"}
	for i, tc := range []struct {
		a, b              any
		total             int
		unit, group, kind string
	}{
		{20, 30, 50, "元", "k1", "donut"}, {20, 30, 60, "元", "k1", "bar"}, {20, 30, 50, "%", "k1", "bar"},
		{-20, 30, 10, "元", "k1", "bar"}, {20, 30, 50, "元", "day", "line"}, {nil, nil, 0, "元", "k1", "table"},
	} {
		m.Unit = tc.unit
		got := Recommend(tc.group, []core.Metric{m}, []core.Row{{"v": tc.a}, {"v": tc.b}}, core.Row{"v": tc.total}, nil)
		if got.Kind != tc.kind {
			t.Error(fmt.Sprint(i), got)
		}
	}
}
