package server

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
)

func TestReportVersionsAndGrants(t *testing.T) {
	p := core.Plan{Source: 5, Metrics: []string{"paid"}, Group: "c2", From: "2026-12-19", To: "2026-12-25"}
	s := core.Spec{Metrics: []core.Metric{{Key: "paid", Level: "member"}}, Dimensions: []core.Dimension{{Key: "c2", Level: "member"}, {Key: "c3", Level: "member"}}}
	layout := &agent.ReportLayout{More: []string{"c3", "day"}, Compare: true}
	for _, l := range []*agent.ReportLayout{nil, layout} {
		raw := core.JSON(savedQuery{Plan: p, Layout: l})
		if l == nil && raw != core.JSON(p) {
			t.Errorf("broke existing reports: %s", raw)
		}
		v, e := reportView(store.Report{Plan: raw, Recipients: "[7]"})
		if e != nil || core.JSON(v.Definition) != core.JSON(p) || core.JSON(v.Layout) != core.JSON(l) || v.Targets[0] != 7 {
			t.Fatal(v, e)
		}
	}
	if hasHiddenGroup(layout, s) || !hasHiddenGroup(&agent.ReportLayout{More: []string{"c4"}}, s) {
		t.Fatal("catalog scope")
	}
	g := access.Builtin("admin")
	g.Scope = "department"
	g.Clearance = "member"
	u := core.Actor{ID: 7, Dept: "华东", Role: "member", Active: true, Access: &core.Authorization{Check: func(string) bool { return true }, Grants: []core.Grant{g}}}
	if e := bindReport(s, u, p, layout); e != nil {
		t.Fatal(e)
	}
	for _, other := range [][]string{{"c4"}, {"c2"}, {"day", "day"}, {""}, {"day", "a", "b", "c"}} {
		if e := bindReport(s, u, p, &agent.ReportLayout{More: other}); e == nil {
			t.Error("invalid additional group", other)
		}
	}
	// A broad grant for one dimension cannot expand the totals of a narrow one.
	wide := g
	wide.Scope = "all"
	wide.Limits = core.Limits{Selected: true, Sources: []core.SourceRule{{ID: 5, Dimensions: []string{"c3"}}}}
	u.Access.Grants = append(u.Access.Grants, wide)
	if e := bindReport(s, u, p, layout); e == nil {
		t.Fatal("mixed row scopes")
	}
	if e := bindReport(s, u, p, nil); e != nil {
		t.Fatal("legacy single report", e)
	}
	g.Codes = []string{"bi:query:execute", "bi:report:create"}
	wide.Codes = []string{"bi:query:execute", "bi:ask:execute"}
	u.Access.Grants = []core.Grant{g, wide}
	if _, e := biIdentity(u, "bi:report:create", "bi:ask:execute"); e == nil {
		t.Fatal("two different grants composed")
	}
	if _, e := biIdentity(core.Actor{}, "bi:report:create", "bi:ask:execute"); e == nil {
		t.Fatal("missing identity accepted")
	}
}
func TestPeriodAndFacts(t *testing.T) {
	p := core.Plan{From: "2024-03-01", To: "2024-03-02", Group: "c2"}
	prev := preceding(p)
	if prev.From != "2024-02-28" || prev.To != "2024-02-29" {
		t.Fatal(prev)
	}
	days := core.Result{Rows: []core.Row{{"day": p.From}}}
	if covered(p, days) == nil {
		t.Fatal("incomplete period")
	}
	days.Rows = append(days.Rows, core.Row{"day": p.To})
	if e := covered(p, days); e != nil {
		t.Fatal(e)
	}
	out := reportResult{Result: core.Result{Plan: p, Metrics: []core.Metric{{Key: "paid", Name: "流水", Agg: "sum", Unit: "元"}, {Key: "ratio", Name: "回报率", Unit: "%"}, {Key: "cost", Name: "消耗", Unit: "元"}},
		Total: core.Row{"paid": json.Number("9007199254740992.01"), "ratio": json.Number("71.5")},
		Rows:  []core.Row{{"c2": "搜索", "paid": json.Number("120.00")}, {"c2": "新增", "paid": 9999999}}},
		Previous: []core.Result{{Plan: prev, Total: core.Row{"paid": json.Number("9007199254740992.02"), "ratio": json.Number("70.0")}, Rows: []core.Row{{"c2": "搜索", "paid": json.Number("100.00")}}}}}
	result := strings.Join(reportInsights(out), " ")
	for _, part := range []string{"减少 0.01元", "增加 1.5 个百分点", "消耗 暂无可计算值", "搜索", "增加 20元"} {
		if !strings.Contains(result, part) {
			t.Fatal(result)
		}
	}
	if strings.Contains(result, "新增") {
		t.Fatal("included non-comparable group")
	}
	if reportChanges(out)["paid"] != "-0.01" {
		t.Fatal("lost subunit changes on a large number")
	}
	out.Rows = append(out.Rows, core.Row{"c2": "广告", "paid": 40})
	out.Previous[0].Rows = append(out.Previous[0].Rows, core.Row{"c2": "广告", "paid": 20})
	text := strings.Join(reportInsights(out), " ")
	if !strings.Contains(text, "「搜索」「广告」") || !strings.Contains(text, "均增加 20元") {
		t.Fatal(text)
	}
	out.Rows[2]["paid"] = 0
	if !strings.Contains(strings.Join(reportInsights(out), " "), "绝对值均为 20元") {
		t.Fatal("missed opposite movements")
	}
}

func TestReconciliationPrecision(t *testing.T) {
	for _, bad := range []string{"", "12,34", "1.2.3", "=1+3", "1/2", "NaN", "滞后", "1%%", "2e7", "-%"} {
		if _, _, _, e := expectedAmount(bad); e == nil {
			t.Error("malformed amount", bad)
		}
	}
	for _, v := range []struct {
		raw, value string
		pct        bool
	}{
		{"￥10,900.13", "10900.13", false}, {"-0.10", "-0.10", false}, {"22.50％", "22.50", true},
	} {
		n, places, pct, e := expectedAmount(v.raw)
		if e != nil || n.FloatString(places) != v.value || pct != v.pct {
			t.Fatal(v, e)
		}
	}
	for k, v := range map[string]string{"20261219": "2026-12-19", "2026/2/1": "2026-02-01", "61": "1900-03-01"} {
		if x, e := historicalGroup(k, true, false); x != v || e != nil {
			t.Fatal(k, x, e)
		}
	}
	if x, e := historicalGroup("61", true, true); x != "1904-03-02" || e != nil {
		t.Fatal(x, e)
	}
}
func TestHistoricalReconciliation(t *testing.T) {
	ms := []core.Metric{{Name: "流水", Key: "gross", Unit: "元", Aliases: "收入"}, {Name: "净额", Key: "net", Aliases: "收入,净收入", Unit: "元"}}
	rows := map[string]core.Row{"东": {"gross": 110, "net": 100}, "南": {"gross": 200, "net": 200}}
	table := office.HistoryTable{Header: []string{"大区", "收入"}, Rows: [][]string{{"东", "100.00"}, {"南", "200"}}}
	req := historyRequest{Group: "c2", GroupColumn: 0, Columns: []historyColumn{{Index: 1}}}
	compare := func() (historyFinding, error) {
		input, e := readExpected(table, req)
		if e != nil {
			return historyFinding{}, e
		}
		found, e := compareHistory(table, req, input, rows, ms)
		if e != nil {
			return historyFinding{}, e
		}
		return found[0], nil
	}
	found, e := compare()
	if e != nil || found.Status != "match" || !slices.Equal(found.Candidates, []string{"net"}) {
		t.Fatal(found, e)
	}
	table.Header[1] = "流水（元）"
	found, e = compare()
	if e != nil || found.Status != "difference" || found.Best.Metric != "gross" {
		t.Fatal("recognized name replaced", found, e)
	}
	table.Header[1] = "收入"
	req.Columns[0].Metric = "gross"
	found, e = compare()
	if e != nil || found.Status != "difference" || found.Best.Metric != "gross" {
		t.Fatal("explicit selection replaced", found, e)
	}
	req.Columns[0].Metric = "secret"
	if _, e = compare(); e == nil {
		t.Fatal("unavailable metric")
	}
	req.Columns[0].Metric = ""
	table.Rows[0][1] = "100.01"
	found, e = compare()
	if e != nil || found.Status != "difference" || found.Best.Differences != 1 || found.Best.Examples[0].Group != "东" || found.Best.Examples[0].Actual != "100.00元" {
		t.Fatal(found, e)
	}
	rows["东"]["gross"] = 100
	table.Rows[0][1] = "100.00"
	found, e = compare()
	if e != nil || found.Status != "ambiguous" || len(found.Candidates) != 2 {
		t.Fatal(found, e)
	}
	table.Rows[0][0] = "南"
	if _, e = compare(); e == nil {
		t.Fatal("duplicate group")
	}
	table.Rows[0][0] = "未知"
	if _, e = compare(); e == nil {
		t.Fatal("mismatched keys")
	}
	table.Rows = table.Rows[1:]
	if _, e = compare(); e == nil {
		t.Fatal("missing group")
	}
}
