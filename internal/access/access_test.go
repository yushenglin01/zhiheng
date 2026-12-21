package access

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"zhiheng/internal/core"
)

func TestCatalog(t *testing.T) {
	all := AllCodes()
	if e := ValidateCodes(all); e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for _, p := range Pages {
		if seen[p.Key] || seen[p.Path] || p.Key == "" || !strings.HasPrefix(p.Path, "/") {
			t.Fatalf("bad registry %+v", p)
		}
		seen[p.Key] = true
		seen[p.Path] = true
	}
	for _, code := range all {
		if len(strings.Split(code, ":")) != 3 {
			t.Fatalf("bad code %q", code)
		}
		for _, dep := range Dependencies(code) {
			if code == dep || !slices.Contains(all, dep) {
				t.Fatal(code, dep)
			}
		}
	}
	for _, bad := range [][]string{{"*"}, {"bi:query:execute", "bi:query:execute"}, {"bi:query:export"}, {"system:user:create", "system:user:view"}, {"task:task:archive", "task:task:view", "task:task:review", "bi:query:execute"}} {
		if _, e := Compile([]core.Grant{{Code: "test", Codes: bad}}, core.Limits{}); e == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	for _, name := range []string{"member", "manager", "admin"} {
		g := Builtin(name)
		a, e := Compile([]core.Grant{g}, core.Limits{})
		if e != nil {
			t.Fatal(e)
		}
		for _, c := range append(all, "unknown") {
			if a.Check(c) != g.Has(c) {
				t.Errorf("mismatch %s %s", name, c)
			}
			if name != "admin" && (strings.HasPrefix(c, "system:") || strings.HasPrefix(c, "data:")) && a.Check(c) {
				t.Errorf("unexpected privilege %s %s", name, c)
			}
		}
	}
	a, e := Compile(nil, core.Limits{})
	if e != nil || a.Check("bi:query:execute") {
		t.Fatal("empty role set must deny")
	}
}
func TestConcurrentImmutablePolicyCache(t *testing.T) {
	var wg sync.WaitGroup
	for id := 0; id < 20; id++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 24; j++ {
				g := Builtin("member")
				if j%2 == 0 {
					g = Builtin("manager")
				}
				g.Code = fmt.Sprintf("sales_%d", i%2)
				a, e := Compile([]core.Grant{g}, core.Limits{})
				if e != nil || a.Check("bi:query:export") != (j%2 == 0) || !a.Check("bi:query:execute") || a.Check("system:role:grant") {
					t.Errorf("cross-grant cache hit %v", e)
					return
				}
			}
		}(id)
	}
	wg.Wait()
}

func TestPlanScopeCannotBeAssembledAcrossRoles(t *testing.T) {
	const query = "bi:query:execute"
	const export = "bi:query:export"
	const pivot = "bi:pivot:execute"
	spec := core.Spec{Owner: "c4", Metrics: []core.Metric{{Key: "spend", Field: "c3", Level: "member"}, {Key: "profit", Field: "c6", Level: "manager"}, {Key: "payroll", Field: "c7", Level: "admin"}}, Dimensions: []core.Dimension{{Key: "c1", Level: "member"}, {Key: "c2", Level: "manager"}}}
	wide := core.Grant{Code: "wide", Scope: "all", Clearance: "member", Codes: []string{query, export}}
	local := core.Grant{Code: "local", Scope: "department", Clearance: "manager", Codes: []string{query, pivot}}
	only := core.Grant{Code: "mine", Scope: "self", Clearance: "manager", Codes: []string{query, export, pivot}}
	actor := func(l core.Limits, grants ...core.Grant) core.Actor {
		a, err := Compile(grants, l)
		if err != nil {
			t.Fatal(err)
		}
		return core.Actor{ID: 5, Login: "u1", Name: "U", Dept: "一部", Role: "member", Active: true, Access: a}
	}
	u := actor(core.Limits{}, wide, local, only)
	p := core.Plan{Source: 1, Metrics: []string{"spend"}, From: "2026-01-01", To: "2026-01-01"}
	demand := func(s core.Spec, u core.Actor, p core.Plan, across string, allowed bool) core.RowFilter {
		t.Helper()
		v, e := s.Bind(u, p, across)
		if (e == nil) != allowed {
			t.Fatalf("action=%q plan=%+v across=%s expected %v, got %v", u.Action, p, across, allowed, e)
		}
		if e == nil {
			return *v.Filter
		}
		return core.RowFilter{}
	}
	if !demand(spec, u, p, "", true).All {
		t.Fatal("lost all")
	}
	p.Group = "c1"
	f := demand(spec, u.WithAction(export), p, "day", true)
	if !f.Self || f.All || len(f.Depts) != 0 || !slices.Equal(f.Fields, []string{"c1", "spend"}) {
		t.Fatalf("pivot export borrowed grants %+v", f)
	}
	demand(spec, actor(core.Limits{}, wide, local).WithAction(export), p, "day", false)
	p.Metrics = []string{"spend", "profit"}
	f = demand(spec, u, p, "", true)
	if !f.Self || f.All || !slices.Equal(f.Depts, []string{"一部"}) {
		t.Fatalf("mixed scope %+v", f)
	}
	f = demand(spec, u.WithAction(export), p, "", true)
	if !f.Self || f.All || len(f.Depts) != 0 {
		t.Fatal(f)
	}
	withoutOwner := spec
	withoutOwner.Owner = ""
	demand(withoutOwner, u.WithAction(export), p, "", false)
	restricted := spec
	restricted.Audience = "selected"
	restricted.Departments = []string{"二部"}
	demand(restricted, u, p, "", false)
	p.Metrics = []string{"spend"}
	f = demand(restricted, u, p, "", true)
	if f.Self || f.All || !slices.Equal(f.Depts, []string{"二部"}) {
		t.Fatal(f)
	}
	restricted.Audience = "admin"
	restricted.Departments = nil
	demand(restricted, u, p, "", false)
	demand(spec, actor(core.Limits{Selected: true}, wide), p, "", false)
	demand(spec, actor(core.Limits{Selected: true, Sources: []core.SourceRule{{ID: 1, Dimensions: []string{}}}}, wide), p, "", false)
	p.Group = ""
	p.FilterBy = "c2"
	p.FilterValue = "广告"
	demand(spec, actor(core.Limits{}, wide), p, "", false)
	p.FilterBy = ""
	p.FilterValue = ""
	p.Metrics = []string{"payroll"}
	demand(spec, u, p, "", false)
	p.Metrics = []string{"profit"}
	local.Limits = core.Limits{Selected: true, Sources: []core.SourceRule{{ID: 1, Metrics: []string{"profit"}}}}
	p.Metrics = []string{"profit", "spend"}
	demand(spec, actor(core.Limits{}, local, wide), p, "", false)
	for _, m := range spec.Catalog(u, 1).Metrics {
		if m.Field != "" || m.Key == "payroll" {
			t.Fatal("metadata exposed")
		}
	}
	u.MustChange = true
	demand(spec, u, p, "", false)
}
func TestDocumentConstraints(t *testing.T) {
	g := core.Grant{Code: "curator", Codes: []string{"knowledge:document:view"}, Scope: "self", Clearance: "member", Limits: core.Limits{Documents: []int64{2, 4}}}
	a, e := Compile([]core.Grant{g}, core.Limits{Documents: []int64{4, 6}})
	if e != nil {
		t.Fatal(e)
	}
	u := core.Actor{ID: 1, Dept: "总部", Active: true, Role: "member", Access: a}
	const view = "knowledge:document:view"
	if !u.DocumentVisible(4, 1, "总部", "member", view) || u.DocumentVisible(4, 1, "分部", "member", view) || u.DocumentVisible(4, 1, "总部", "manager", view) || u.DocumentVisible(4, 2, "总部", "member", view) || u.DocumentVisible(2, 1, "总部", "member", view) || u.DocumentVisible(6, 1, "总部", "member", view) || u.DocumentVisible(4, 1, "总部", "member", "knowledge:document:delete") {
		t.Fatal("document grant mismatch")
	}
}
