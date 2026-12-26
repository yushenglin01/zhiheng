package server

import (
	"testing"
	"time"

	"zhiheng/internal/access"
	"zhiheng/internal/analytics"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func TestMonitorAccessAndRowContainment(t *testing.T) {
	one := access.Builtin("member")
	two := one
	one.Codes = []string{"bi:card:view", "bi:query:execute", "bi:pivot:execute", "bi:report:view", "bi:report:run"}
	two.Codes = []string{"bi:card:view", "bi:query:execute", "task:task:view", "task:task:create", "task:task:review"}
	u := core.Actor{ID: 3, Active: true, Dept: "alpha", Role: "member", Access: &core.Authorization{Check: func(string) bool { return true }, Grants: []core.Grant{one, two}}}
	if _, err := analysisIdentity(u, true, monitorActions(false)...); err != nil {
		t.Fatal(err)
	}
	if _, err := analysisIdentity(u, true, monitorActions(true)...); err == nil {
		t.Fatal("unrelated grants combined")
	}
	u.Access.Grants = []core.Grant{access.Builtin("member")}
	if _, err := analysisIdentity(u, true, monitorActions(true)...); err != nil {
		t.Fatal(err)
	}
	all := &core.RowFilter{All: true}
	east := &core.RowFilter{Depts: []string{"east"}}
	both := &core.RowFilter{Depts: []string{"west", "east"}}
	self := &core.RowFilter{Self: true}
	for _, v := range []struct {
		a, b *core.RowFilter
		ok   bool
	}{
		{all, both, true}, {both, east, true}, {east, both, false}, {east, all, false}, {east, east, true}, {all, self, true}, {self, self, false}, {nil, all, false}, {east, nil, false},
	} {
		if containsRows(v.a, v.b) != v.ok {
			t.Fatal(v)
		}
	}
}
func TestMonitorScheduleAndIdempotency(t *testing.T) {
	base := time.Date(2026, 12, 31, 23, 59, 0, 0, config.Shanghai)
	if !nextCheck(base.UTC(), "00:05").Equal(base.Add(6*time.Minute)) || !nextCheck(base, "23:59").Equal(base.AddDate(0, 0, 1)) || !nextCheck(base, "").Equal(base.Add(time.Minute)) {
		t.Fatal("incorrect next check")
	}
	p := analytics.Plan{Design: analytics.Design{From: "2026-01-10", To: "2026-01-12"}, Sources: []analytics.Ref{{ID: 1, Version: 4}}}
	id := int64(4)
	m := monitor{Generation: 3, Metric: "sales", Policy: core.JSON(analytics.Policy{Metric: "sales", Limit: 10}), AssigneeID: &id, AssigneeRevision: 1}
	k := m.key(p)
	m.Version++
	m.Attempt++
	m.Schedule = "09:00"
	if m.key(p) != k {
		t.Fatal("schedule change created a second incident")
	}
	for _, change := range []func(*monitor){func(q *monitor) { q.Policy = core.JSON(analytics.Policy{Metric: "sales", Limit: 11}) }, func(q *monitor) { q.Generation++ }, func(q *monitor) { q.AssigneeID = nil }, func(q *monitor) { q.AssigneeRevision++ }} {
		q := m
		change(&q)
		if q.key(p) == k {
			t.Fatal("rule change lost")
		}
	}
	if m.key(p.Window(1)) == k {
		t.Fatal("rolling window not included")
	}
	p.Sources[0].Version++
	if m.key(p) == k {
		t.Fatal("new release not included")
	}
}
func TestReplayedCheckCanPrecedeHistory(t *testing.T) {
	m := monitorCard{Marker: "first"}
	for id := int64(12); id >= 2; id-- {
		m.addCheck(monitorCheck{ID: id, Status: "normal", Fingerprint: "other"}, "")
	}
	if m.LastCheck != nil {
		t.Fatal("unrelated check selected")
	}
	m.addCheck(monitorCheck{ID: 1, Status: "alert", Fingerprint: "first", Signals: "actual,period"}, "approved")
	if len(m.History) != 10 || m.History[0].ID != 12 || m.History[9].ID != 3 {
		t.Fatal("history must stay bounded and chronological", m.History)
	}
	if v := m.LastCheck; v == nil || v.ID != 1 || v.Stage != "approved" || len(v.Signals) != 2 || v.Signals[0] != "actual" {
		t.Fatal("missing replayed signal", v)
	}
}

func TestBriefingReviewMatchesVisibleEvidence(t *testing.T) {
	r := analysisReport{Insight: analytics.Insight{Scope: "one", From: "2026-12-01", To: "2026-12-07"}}
	if r.reviewKey() != "" {
		t.Fatal("empty evidence was marked reviewable")
	}
	r.Insight.Evidence = []analytics.Fact{{ID: "total", Text: "总额 10"}}
	k := r.reviewKey()
	if k == "" || r.reviewKey() != k {
		t.Fatal("unstable preview")
	}
	for _, change := range []func(*analysisReport){
		func(x *analysisReport) { x.Insight.Scope = "two" },
		func(x *analysisReport) { x.Insight.Evidence = []analytics.Fact{{ID: "total", Text: "总额 12"}} },
		func(x *analysisReport) { x.Insight.Notes = []string{"样本较少"} },
		func(x *analysisReport) { x.Insight.Policy.Limit = 2 },
		func(x *analysisReport) { x.Sources = []analytics.Ref{{ID: 9, Version: 10}} },
		func(x *analysisReport) { x.Insight.To = "2026-12-08" },
		func(x *analysisReport) { x.Insight.Drivers = []analytics.Breakdown{{Key: "k1"}} },
	} {
		copy := r
		change(&copy)
		if copy.reviewKey() == k {
			t.Error("did not require a new preview")
		}
	}
}

func TestGroupSelectionUsesVisibleSharedDimensionsAndExactPreview(t *testing.T) {
	var b analytics.Binding
	b.Groups = []string{"day", "k1", "k2"}
	b.Links = []analytics.Link{{Name: "渠道"}, {Name: "产品分组"}, {Name: "内部代码", Hidden: true}}
	b.Shared = []int{0, 2}
	b.Compare = true
	if keys := groupKeys(b); len(keys) != 1 || keys[0] != "k1" {
		t.Fatal("attribute or hidden grouping exposed", keys)
	}
	b.FilterBy = "k1"
	if groupKeys(b) != nil {
		t.Fatal("cannot replace a saved filter")
	}
	d := analytics.Driver{Label: "a", Presence: "both", Previous: 100, Current: 85}
	r := analysisReport{Insight: analytics.Insight{
		Evidence: []analytics.Fact{{ID: "total", Text: "sum"}},
		Drivers:  []analytics.Breakdown{{Key: "k1", Rows: []analytics.Driver{d, {Label: "rest", Presence: "rest"}, {Label: "lost", Presence: "lost"}}}},
	}}
	q := groupRequest{Group: "k1", Position: 1, ReviewKey: r.reviewKey()}
	got, err := q.selected(r)
	if err != nil || got.Label != "a" || !got.Matches(analytics.Movement{Previous: 100, Current: 85}) || got.Matches(analytics.Movement{Previous: 100, Current: 84}) {
		t.Fatal(got, err)
	}
	for _, pos := range []int{-1, 0, 2, 3, 4, 8} {
		q.Position = pos
		if _, err = q.selected(r); err == nil {
			t.Fatal("unavailable position", pos)
		}
	}
	q.Position = 1
	r.Insight.Drivers[0].Rows[0].Label = "changed"
	if _, err = q.selected(r); err == nil {
		t.Fatal("stale group review")
	}
}

func TestHistoryPlanDoesNotReadFutureOrOverlap(t *testing.T) {
	p := analytics.Plan{Design: analytics.Design{From: "2026-12-19", To: "2026-12-25", Compare: true}}
	h, ok := historyPlan(p, "2026-11-01")
	if !ok || h.From != "2026-11-28" || h.To != "2026-12-11" || h.Compare {
		t.Fatal(h)
	}
	if _, ok = historyPlan(p, "2026-12-12"); ok {
		t.Fatal("no more history")
	}
	p.Compare = false
	h, ok = historyPlan(p, "2026-12-16")
	if !ok || h.From != "2026-12-16" || h.To != "2026-12-18" {
		t.Fatal(h)
	}
	p.From = "2026-08-01"
	if _, ok = historyPlan(p, "2026-08-01"); ok {
		t.Fatal("unexpected extra request for long window")
	}
}
