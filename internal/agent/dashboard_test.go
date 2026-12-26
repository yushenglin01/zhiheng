package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
)

func dashboardFixture() ([]analytics.Source, analytics.Design) {
	pay := reportSpec()
	pay.Metrics = pay.Metrics[:1]
	pay.Metrics[0].WhereValue = "never-send-this-condition"
	spend := core.Spec{
		Date: "c0", Dept: "c1",
		Dimensions: []core.Dimension{{Key: "c2", Name: "游戏"}, {Key: "c3", Name: "渠道"}},
		Metrics:    []core.Metric{{Key: "cost", Name: "消耗", Agg: "sum", Unit: "元", Field: "c6"}},
	}
	sources := []analytics.Source{
		{Ref: analytics.Ref{ID: 1, Version: 3}, Name: "成功支付", From: "2026-12-09", To: "2026-12-25", Spec: pay},
		{Ref: analytics.Ref{ID: 2, Version: 4}, Name: "计划费用", From: "2026-12-12", To: "2026-12-26", Spec: spend},
	}
	return sources, analytics.Design{
		Title: "投放看板", From: "2026-12-19", To: "2026-12-25", Compare: true,
		Metrics:  []string{"s1_paid", "s2_cost"},
		Links:    []analytics.Link{{Name: "渠道", Fields: []string{"c2", "c3"}}, {Name: "游戏", Fields: []string{"c3", "c2"}}},
		Formulas: []analytics.Formula{{Name: "回报率", Op: "percent", Left: "s1_paid", Right: "s2_cost"}},
		Charts: []analytics.Chart{
			{Group: "day", Kind: "line", Metric: "s1_paid"}, {Group: "day", Kind: "line", Metric: "s2_cost"},
			{Group: "k1", Kind: "bar", Metric: "calc1"}, {Group: "k2", Kind: "bar", Metric: "calc1"},
			{Group: "k1", Kind: "donut", Metric: "s1_paid"}, {Group: "k2", Kind: "table", Metric: "s2_cost"},
		},
	}
}

const dashboardQuestion = "生成 2026-12-19 至 2026-12-25 的投放看板，按渠道和游戏比较成功流水和消耗，附环比"

func TestDesignDashboardControlledPlan(t *testing.T) {
	src, design := dashboardFixture()
	terms, e := DashboardTerms(dashboardQuestion, src, nil)
	if e != nil || terms.Clarify != nil || !slices.Equal(terms.Metrics, design.Metrics) {
		t.Fatal(terms, e)
	}
	model := &biChat{answer: core.JSON(design)}
	p, e := DesignDashboard(context.Background(), model, src, terms, time.Now())
	if e != nil || len(p.Charts) != 6 || p.Match != "strict" || p.Sources[1] != src[1].Ref || src[0].Spec.Metrics[0].Key != "paid" {
		t.Fatal(e, p)
	}
	for _, bad := range []string{"never-send-this-condition", "c6", "c7", "whereValue", "password", "uniqueBy", "\"version\""} {
		if strings.Contains(model.input.Message, bad) {
			t.Fatal("leaked", bad, model.input.Message)
		}
	}
	for _, want := range []string{`"availableFrom":"2026-12-12"`, `"availableTo":"2026-12-25"`, `"requestedFrom":"2026-12-19"`, `"s1_paid"`} {
		if !strings.Contains(model.input.Message, want) {
			t.Fatal(want, model.input.Message)
		}
	}
	for name, edit := range map[string]func(*analytics.Design){
		"wrong period":      func(d *analytics.Design) { d.From = "2026-12-21" },
		"no comparison":     func(d *analytics.Design) { d.Compare = false },
		"invented filter":   func(d *analytics.Design) { d.FilterBy = "k1"; d.FilterValue = "渠道" },
		"invented formula":  func(d *analytics.Design) { d.Formulas[0].Op = "sql" },
		"hidden metric":     func(d *analytics.Design) { d.Metrics[1] = "s2_secret" },
		"swapped source":    func(d *analytics.Design) { d.Metrics[1] = "s1_cost" },
		"missing dimension": func(d *analytics.Design) { d.Links = d.Links[:1]; d.Charts = nil },
		"unapproved remap":  func(d *analytics.Design) { d.Links[0].Labels = []analytics.Rename{{Source: 1, From: "a", To: "b"}} },
		"missing key":       func(d *analytics.Design) { d.Links[0].Fields = nil },
		"private dimension": func(d *analytics.Design) { d.Links[0].Fields[0] = "c8" },
		"bad chart":         func(d *analytics.Design) { d.Charts[0].Kind = "donut" },
		"duplicate chart":   func(d *analytics.Design) { d.Charts[1] = d.Charts[0] },
		"too many":          func(d *analytics.Design) { d.Charts = make([]analytics.Chart, 9) },
	} {
		_, d := dashboardFixture()
		edit(&d)
		model.answer = core.JSON(d)
		if _, e = DesignDashboard(context.Background(), model, src, terms, time.Now()); e == nil {
			t.Error(name)
		}
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(core.JSON(design)), &raw); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"sql", "dayOnly", "sources", "match", "lookup", "total"} {
		raw[field] = true
		model.answer = core.JSON(raw)
		if _, e = DesignDashboard(context.Background(), model, src, terms, time.Now()); e == nil {
			t.Error(field)
		}
		delete(raw, field)
	}
}

func TestDesignDashboardAmbiguityAndDateOnly(t *testing.T) {
	src, design := dashboardFixture()
	src[1].Spec.Metrics[0].Name = "成功流水"
	terms, e := DashboardTerms("查询成功流水", src, nil)
	if e != nil || terms.Clarify == nil || len(terms.Clarify.Options) != 2 {
		t.Fatal(e, terms)
	}
	model := &biChat{}
	if _, e = DesignDashboard(context.Background(), model, src, terms, time.Now()); e == nil || model.calls != 0 {
		t.Fatal("unresolved question reached model")
	}
	terms, e = DashboardTerms("查询成功流水", src, map[string]string{"成功流水": "s2_cost"})
	if e != nil || !slices.Equal(terms.Metrics, []string{"s2_cost"}) {
		t.Fatal(e, terms)
	}
	design.Links, design.Charts = nil, nil
	model.answer = core.JSON(design)
	p, e := DesignDashboard(context.Background(), model, src, terms, time.Now())
	if e != nil || p.DayOnly {
		t.Fatal(e, p)
	}
	if _, e = analytics.Bind(p, src); e == nil {
		t.Fatal("unconfirmed implicit join")
	}
	p.DayOnly = true
	if _, e = analytics.Bind(p, src); e != nil {
		t.Fatal(e)
	}
}
func TestDesignDimensionSnapshotAndExplicitFilter(t *testing.T) {
	src, d := dashboardFixture()
	src = append(src, analytics.Source{Ref: analytics.Ref{ID: 3, Version: 5, Lookup: true}, From: "2026-12-26", To: "2026-12-26", Name: "产品字典", Spec: core.Spec{
		Dimensions: []core.Dimension{{Key: "c2", Name: "游戏"}, {Key: "c3", Name: "分组类型"}},
		Metrics:    []core.Metric{{Key: "lookup_records", Name: "不参与的条数", Agg: "count"}},
	}})
	d.Links[0].Fields = append(d.Links[0].Fields, "")
	d.Links[1].Fields = append(d.Links[1].Fields, "c2")
	d.Links = append(d.Links, analytics.Link{Name: "分组类型", Fields: []string{"", "", "c3"}})
	d.FilterBy, d.FilterValue = "k1", "搜索"
	terms, e := DashboardTerms(dashboardQuestion+"，渠道=搜索，展示分组类型", src, nil)
	if e != nil {
		t.Fatal(e)
	}
	model := &biChat{answer: core.JSON(d)}
	plan, e := DesignDashboard(context.Background(), model, src, terms, time.Now())
	if e != nil || !plan.Sources[2].Lookup || strings.Contains(model.input.Message, "lookup_records") {
		t.Fatal(e, plan, model.input.Message)
	}
	d.FilterValue = "其他"
	model.answer = core.JSON(d)
	if _, e = DesignDashboard(context.Background(), model, src, terms, time.Now()); e == nil {
		t.Fatal("changed filter")
	}
}
