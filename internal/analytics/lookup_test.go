package analytics

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"zhiheng/internal/core"
)

func snapshot(t *testing.T) (Plan, []Source, []Table) {
	t.Helper()
	p, ss, data := setup()
	for i := range ss {
		ss[i].From, ss[i].To = "2026-12-12", day
	}
	s := Source{Ref: Ref{ID: 12, Version: 22, Lookup: true}, Name: "渠道字典", From: "2027-01-02", To: "2027-01-02", Spec: core.Spec{
		Dimensions: []core.Dimension{{Key: "c6", Name: "渠道"}, {Key: "c7", Name: "渠道类型"}},
		Metrics:    []core.Metric{{Key: "private_count", Name: "字典数量", Agg: "count"}},
	}}
	ss = append(ss, s)
	p.Sources = append(p.Sources, s.Ref)
	p.Links[0].Fields = append(p.Links[0].Fields, "c6")
	p.Links[0].Hidden = true
	p.Links = append(p.Links, Link{Name: "省份", Fields: []string{"c3", "c3", ""}}, Link{Name: "渠道类型", Fields: []string{"", "", "c7"}})
	for i := range data {
		for _, row := range data[i].Grain {
			row["c3"] = "上海"
		}
		data[i].Views["k2"] = []core.Row{{"c3": "上海", "value": data[i].Total["value"]}}
	}
	data = append(data, Table{Grain: []core.Row{
		{"scope_dept": "D运营", "c6": "南", "c7": "线上", "__zh_rows": 1},
		{"scope_dept": "D运营", "c6": "北", "c7": "线下", "__zh_rows": 1},
		{"scope_dept": "D其他", "c6": "南", "c7": "不可见", "__zh_rows": 1},
	}})
	return p, ss, data
}

func TestSnapshotMatchesSubsetWithoutDates(t *testing.T) {
	p, ss, data := snapshot(t)
	if from, to := CommonRange(ss); from != "2026-12-12" || to != day {
		t.Fatal(from, to)
	}
	b, e := Bind(p, ss)
	if e != nil || !slices.Equal(b.Groups, []string{"day", "k2", "k3"}) {
		t.Fatal(e, b.Groups)
	}
	result, e := b.Merge(data, true)
	if e != nil || result.Proof.Matched != 2 || result.Proof.RawRows[2] != 3 || len(result.Views[2]) != 2 {
		t.Fatal(e, result)
	}
	body := core.JSON(result)
	for _, bad := range []string{"private_count", "不可见", "scope_dept", "D运营", "__zh_rows", `"k1"`} {
		if strings.Contains(body, bad) {
			t.Fatal(bad, body)
		}
	}
	for _, r := range result.Views[2] {
		if r["k3"] == "线上" && (r["s1_value"] != json.Number("60") || r["calc1"] != json.Number("60")) {
			t.Fatal(r)
		}
	}
	p.FilterBy, p.FilterValue = "k2", "上海"
	b, e = Bind(p, ss)
	if e != nil || b.Inputs[0].Query.FilterBy != "c3" || b.Inputs[2].Query.FilterBy != "" {
		t.Fatal(e, b.Inputs)
	}
	data[2].Grain[0]["scope_dept"] = "D其他地区"
	if _, e = b.Merge(data, true); e == nil {
		t.Fatal("joined a key in a different department")
	}
}

func TestSnapshotNeverMultipliesOrDonatesMeasures(t *testing.T) {
	p, ss, data := snapshot(t)
	b, e := Bind(p, ss)
	if e != nil {
		t.Fatal(e)
	}
	data[2].Grain = append(data[2].Grain, core.Row{"scope_dept": "D运营", "c6": "南", "c7": "其他", "__zh_rows": 1})
	if _, e = b.Merge(data, true); e == nil {
		t.Fatal("ambiguous snapshot key")
	}
	for name, mutate := range map[string]func(*Plan, []Source){
		"measure":       func(p *Plan, _ []Source) { p.Metrics = append(p.Metrics, "s3_private_count") },
		"no key":        func(p *Plan, _ []Source) { p.Links[0].Fields[2] = "" },
		"unused":        func(p *Plan, _ []Source) { p.Links = p.Links[:2] },
		"empty catalog": func(p *Plan, ss []Source) { ss[2].Spec.Metrics = nil },
		"partial":       func(p *Plan, _ []Source) { p.Match = "full" },
		"two of three":  func(p *Plan, _ []Source) { p.Links[0].Fields[0] = "" },
		"role change":   func(p *Plan, _ []Source) { p.Sources[2].Lookup = false },
		"no fact": func(p *Plan, ss []Source) {
			for i := range ss {
				ss[i].Lookup = true
				p.Sources[i] = ss[i].Ref
			}
		},
	} {
		p, ss, _ := snapshot(t)
		mutate(&p, ss)
		if _, err := Bind(p, ss); err == nil {
			t.Error(name)
		}
	}
}

func TestFilterAliasesAreReversible(t *testing.T) {
	p, ss, _ := setup()
	p.FilterBy, p.FilterValue = "k1", "南"
	b, e := Bind(p, ss)
	if e != nil || b.Inputs[1].Query.FilterValue != "a" || !b.Inputs[1].CheckAlias || b.Inputs[0].CheckAlias {
		t.Fatal(e, b.Inputs)
	}
	p.FilterValue = "a"
	if _, e = Bind(p, ss); e == nil {
		t.Fatal("accepted an obsolete value")
	}
	p.Links[0].Labels = append(p.Links[0].Labels, Rename{2, "南", "a"})
	b, e = Bind(p, ss)
	if e != nil || b.Inputs[1].Query.FilterValue != "南" || b.Inputs[1].CheckAlias {
		t.Fatal(e, b.Inputs)
	}
}

func TestSingleSourceAndDateConfirmation(t *testing.T) {
	p, ss, data := setup()
	p.Links = nil
	p.DayOnly = true
	b, e := Bind(p, ss)
	if e != nil || len(b.Groups) != 1 {
		t.Fatal(e, b)
	}
	p.DayOnly = false
	p.Sources = p.Sources[:1]
	p.Metrics = p.Metrics[:1]
	p.Formulas = nil
	b, e = Bind(p, ss[:1])
	if e != nil {
		t.Fatal(e)
	}
	a, e := b.Single(data[0])
	if e != nil || len(a.Views) != 1 || a.Total["s1_value"] != 80 {
		t.Fatal(e, a)
	}
	p.From = "2026-12-24"
	b, e = Bind(p, ss[:1])
	if e != nil {
		t.Fatal(e)
	}
	if _, e = b.Single(data[0]); e == nil {
		t.Fatal("missing day accepted")
	}
	if p.Window(2).From != "2026-12-22" || p.Window(2).To != "2026-12-23" {
		t.Fatal(p.Window(2))
	}
}
