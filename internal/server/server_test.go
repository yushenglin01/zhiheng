package server

import (
	"encoding/csv"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zhiheng/internal/access"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func TestReportDoesNotConfuseZeroWithMissing(t *testing.T) {
	r := core.Result{Metrics: []core.Metric{{Key: "x"}}, Rows: []core.Row{{"day": "2026-12-01", "x": 0}, {"day": "2026-12-02", "x": nil}}}
	if !hasDataOn(r, "2026-12-01") || hasDataOn(r, "2026-12-02") || hasDataOn(r, "2026-12-03") {
		t.Fatal("incorrect per-user report availability")
	}
}
func TestReportCalendar(t *testing.T) {
	for _, v := range []struct{ day, mode, from, to string }{
		{"2024-03-01", "previous_month", "2024-02-01", "2024-02-29"},
		{"2025-03-31", "previous_month", "2025-02-01", "2025-02-28"},
		{"2025-01-01", "previous_month", "2024-12-01", "2024-12-31"},
		{"2025-01-05", "previous_week", "2024-12-23", "2024-12-29"},
		{"2025-01-06", "previous_week", "2024-12-30", "2025-01-05"},
		{"2025-01-06", "rolling", "2024-12-30", "2025-01-05"},
	} {
		if x, y := reportPeriod(v.day, v.mode, 7); x != v.from || y != v.to {
			t.Errorf("%v got %s / %s", v, x, y)
		}
	}
	if !validCalendar("weekly", 7, "previous_week") || !validCalendar("monthly", 31, "previous_month") || validCalendar("weekly", 0, "rolling") || validCalendar("monthly", 32, "rolling") || validCalendar("daily", 0, "unrestricted") {
		t.Fatal("bad calendar checks")
	}
}
func TestReportWindowAndRecipients(t *testing.T) {
	f, to := reportWindow("2024-03-01", 7)
	if f != "2024-02-23" || to != "2024-02-29" {
		t.Fatal(f, to)
	}
	manager := core.Actor{ID: 1, Dept: "A", Role: "manager", Active: true}
	me := core.Actor{ID: 2, Dept: "A", Role: "member", Active: true}
	other := core.Actor{ID: 3, Dept: "B", Role: "member", Active: true}
	admin := core.Actor{ID: 4, Dept: "A", Role: "admin", Active: true}
	if canDeliver(me, me) {
		t.Fatal("unresolved actor permitted")
	}
	for _, u := range []*core.Actor{&manager, &me, &other, &admin} {
		var e error
		u.Access, e = access.Compile([]core.Grant{access.Builtin(u.Role)}, core.Limits{})
		if e != nil {
			t.Fatal(e)
		}
	}
	if !canDeliver(me, me) || !canDeliver(manager, me) || !canDeliver(admin, other) || canDeliver(manager, other) || canDeliver(me, manager) || canDeliver(manager, admin) {
		t.Fatal("recipient matrix")
	}
	me.MustChange = true
	other.Active = false
	if canDeliver(admin, me) || canDeliver(admin, other) || canDeliver(other, other) {
		t.Fatal("recipient not active")
	}
}
func TestSafeRollback(t *testing.T) {
	old := core.Spec{Dept: "c9", Date: "c8", Metrics: []core.Metric{
		{Key: "m", Field: "c2", Level: "member"}, {Key: "k", Field: "c3", Level: "manager"}, {Key: "p", Field: "c4", Level: "member"}, {Key: "new", Field: "c5", Level: "member"}},
		Dimensions: []core.Dimension{{Key: "c1", Level: "member"}, {Key: "c6", Level: "member"}}}
	live := core.Spec{Dept: "c1", Date: "c0", Metrics: []core.Metric{
		{Key: "m", Field: "c2", Level: "manager"}, {Key: "k", Field: "c3", Level: "member"}, {Key: "p", Field: "c5", Level: "member"}},
		Dimensions: []core.Dimension{{Key: "c1", Level: "admin"}}}
	x, e := safeRollback(core.JSON(old), core.JSON(live))
	if e != nil {
		t.Fatal(e)
	}
	var result core.Spec
	if e = json.Unmarshal([]byte(x), &result); e != nil {
		t.Fatal(e)
	}
	if result.Dept != live.Dept || result.Date != live.Date {
		t.Fatal("unsafe date or scope change")
	}
	for i, m := range result.Metrics {
		if i < 2 && m.Level != "manager" || i >= 2 && m.Level != "admin" {
			t.Fatal("downgrade", m)
		}
	}
	for _, d := range result.Dimensions {
		if d.Level != "admin" {
			t.Fatal(d)
		}
	}
}
func TestGuardedCSV(t *testing.T) {
	for _, s := range []string{"+value", "  -1", "=value", "\t@command", "\n=f"} {
		if safeCell(s) != "'"+s {
			t.Error(s)
		}
	}
	w := httptest.NewRecorder()
	sendCSV(w, core.Result{Plan: core.Plan{Group: "c2"}, Metrics: []core.Metric{{Name: "=unsafe", Key: "m", Unit: "元"}}, Rows: []core.Row{{"c2": "@unsafe", "m": -2.5}}})
	rows, e := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
	if e != nil || len(rows) != 2 || rows[0][1] != "'=unsafe 元" || rows[1][0] != "'@unsafe" || rows[1][1] != "-2.5" {
		t.Fatal(e, rows)
	}
}
func TestDemoFixture(t *testing.T) {
	in, s := Sample(time.Date(2026, 1, 2, 0, 0, 0, 0, config.Shanghai))
	snap, e := in.Read(t.Context(), config.Services{})
	if e != nil || snap.Rows != 2700 {
		t.Fatal(e)
	}
	if e = s.Validate(snap.Columns); e != nil {
		t.Fatal(e)
	}
}
func TestPublicBoundary(t *testing.T) {
	h := New(nil, config.Config{PublicURL: "https://data.internal", Secure: true}, nil).Handler()
	for _, tc := range []struct {
		method, path, origin, typ string
		want                      int
	}{
		{"GET", "/livez", "", "", 200},
		{"GET", "/api/not-found", "", "", 404},
		{"GET", "/assets/unknown.js", "", "", 404},
		{"POST", "/api/login", "https://outside.invalid", "application/json", 403},
		{"POST", "/api/login", "https://data.internal", "text/plain", 415},
		{"GET", "/api/users/0", "", "", 404},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		w := httptest.NewRecorder()
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Content-Type", tc.typ)
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %d", tc.path, w.Code)
		}
		for _, k := range []string{"Strict-Transport-Security", "Content-Security-Policy", "X-Request-ID", "Referrer-Policy", "X-Content-Type-Options"} {
			if w.Header().Get(k) == "" {
				t.Error("missing", k)
			}
		}
	}
}
