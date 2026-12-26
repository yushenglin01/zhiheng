package server

import (
	"slices"
	"testing"

	"zhiheng/internal/access"
	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
)

func TestDashboardReleaseBinding(t *testing.T) {
	spec := core.Spec{Metrics: []core.Metric{
		{Key: "allowed", Name: "公开", Level: "member", Field: "c4"},
		{Key: "protected", Name: "受限", Level: "admin", Field: "c5"},
	}}
	g := access.Builtin("member")
	u := core.Actor{ID: 1, Active: true, Role: "member", Dept: "华东", Access: &core.Authorization{Check: func(string) bool { return true }, Grants: []core.Grant{g}}}
	meta := dashboardRelease{Requested: 18, SourceID: 7, CurrentID: 20, Spec: core.JSON(spec), Compatible: true}
	catalog := dashboardCatalog{18: meta}
	ref := analytics.Ref{ID: 7, Version: 18, Lookup: true}
	if _, _, e := catalog.resolve(u, []analytics.Ref{ref}, false); e == nil {
		t.Fatal("old one-off request accepted")
	}
	src, raw, e := catalog.resolve(u, []analytics.Ref{ref}, true)
	if e != nil || len(src) != 1 || !src[0].Lookup || src[0].Version != 20 || len(src[0].Spec.Metrics) != 1 || src[0].Spec.Metrics[0].Field != "" || len(raw[0].Metrics) != 2 {
		t.Fatal(src, e)
	}
	for _, bad := range []analytics.Ref{{ID: 9, Version: 18}, {ID: 7, Version: 19}} {
		if _, _, e = catalog.resolve(u, []analytics.Ref{bad}, true); e == nil {
			t.Fatal("wrong source/version accepted", bad)
		}
	}
	meta.Compatible = false
	catalog[18] = meta
	if _, _, e = catalog.resolve(u, []analytics.Ref{ref}, true); e == nil {
		t.Fatal("rebound after definition change")
	}
	spec.Audience = "admin"
	meta.Compatible, meta.Spec = true, core.JSON(spec)
	catalog[18] = meta
	if _, _, e = catalog.resolve(u, []analytics.Ref{ref}, true); e != core.Denied {
		t.Fatal("stale permissions", e)
	}
}

func TestDashboardGrantCoversWholeJoin(t *testing.T) {
	spec := core.Spec{Dimensions: []core.Dimension{{Key: "c2", Name: "渠道", Level: "member"}, {Key: "c3", Name: "游戏", Level: "member"}}, Metrics: []core.Metric{{Key: "amount", Name: "金额", Unit: "元", Agg: "sum", Level: "member"}}}
	ss := []analytics.Source{
		{Ref: analytics.Ref{ID: 1, Version: 2}, Spec: spec, Name: "消耗"},
		{Ref: analytics.Ref{ID: 3, Version: 5}, Spec: spec, Name: "支付"},
	}
	p := analytics.Plan{Sources: []analytics.Ref{ss[0].Ref, ss[1].Ref}, Match: "strict", Design: analytics.Design{Title: "渠道报表", From: "2026-12-19", To: "2026-12-25", Metrics: []string{"s1_amount", "s2_amount"}, Links: []analytics.Link{{Name: "渠道", Fields: []string{"c2", "c2"}}, {Name: "游戏", Hidden: true, Fields: []string{"c3", "c3"}}}}}
	b, e := analytics.Bind(p, ss)
	if e != nil {
		t.Fatal(e)
	}
	vs := []core.Spec{spec, spec}
	g := access.Builtin("member")
	g.Scope = "department"
	u := core.Actor{ID: 8, Active: true, Dept: "华东", Role: "member", Access: &core.Authorization{Check: func(string) bool { return true }, Grants: []core.Grant{g}}}
	users, e := scopeDashboard(b, vs, u)
	if e != nil || len(users) != 2 || !slices.Equal(users[0].Filter.Depts, []string{"华东"}) || !slices.Equal(users[1].Filter.Fields, []string{"amount", "c2", "c3"}) {
		t.Fatal(e, users)
	}
	restrict := func(g core.Grant, id int64, dims ...string) core.Grant {
		g.Limits = core.Limits{Selected: true, Sources: []core.SourceRule{{ID: id, Dimensions: dims}}}
		return g
	}
	fraud := g
	fraud.Scope = "all"
	noPivot := g
	noPivot.Codes = []string{"bi:query:execute", "bi:card:view"}
	for name, grants := range map[string][]core.Grant{
		"different departments": {restrict(fraud, 1), restrict(g, 3)},
		"union of fields":       {restrict(g, 1, "c2"), restrict(g, 1, "c3"), restrict(g, 3)},
		"missing pivot":         {noPivot},
		"second source absent":  {restrict(g, 1)},
		"hidden key absent":     {restrict(g, 1, "c2"), restrict(g, 3)},
	} {
		u.Access.Grants = grants
		if _, e := scopeDashboard(b, vs, u); e == nil {
			t.Error(name)
		}
	}
	u.Access.Grants = []core.Grant{g, restrict(fraud, 1, "c2")}
	users, e = scopeDashboard(b, vs, u)
	if e != nil || users[0].Filter.All {
		t.Fatal("partial wide grant donated rows", e)
	}
	u.Access.Grants = []core.Grant{noPivot, {Codes: []string{"bi:pivot:execute", "bi:query:execute"}, Scope: "all", Clearance: "member"}}
	if _, e = dashboardActor(&request{Actor: u}, "bi:card:view", true); e == nil {
		t.Fatal("combined permissions of different grants")
	}
	u.Access.Grants = []core.Grant{g}
	if _, e = dashboardActor(&request{Actor: u}, "bi:card:view", true); e != nil {
		t.Fatal(e)
	}
	if _, e = dashboardActor(&request{Actor: u}, "bi:query:export", true); e == nil {
		t.Fatal("reader exported")
	}
}
