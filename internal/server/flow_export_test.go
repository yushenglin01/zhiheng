package server

import (
	"testing"
	"zhiheng/internal/core"
)

func TestReportExportScope(t *testing.T) {
	a := &core.RowFilter{Fields: []string{"channel", "spend"}, Depts: []string{"华东运营", "华南运营"}}
	for _, c := range []struct {
		name string
		b    *core.RowFilter
		ok   bool
	}{
		{"department order", &core.RowFilter{Fields: a.Fields, Depts: []string{"华南运营", "华东运营"}}, true},
		{"missing department", &core.RowFilter{Fields: a.Fields, Depts: []string{"华东运营"}}, false},
		{"different department", &core.RowFilter{Fields: a.Fields, Depts: []string{"华东运营", "华北运营"}}, false},
		{"different fields", &core.RowFilter{Fields: []string{"channel", "revenue"}, Depts: a.Depts}, false},
		{"self and department", &core.RowFilter{Fields: a.Fields, Depts: a.Depts, Self: true}, false},
		{"all", &core.RowFilter{Fields: a.Fields, All: true}, false},
		{"missing", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if equalScope(a, c.b) != c.ok || equalScope(c.b, a) != c.ok {
				t.Error("scope mismatch")
			}
		})
	}
	all := &core.RowFilter{All: true, Fields: a.Fields}
	if !equalScope(all, &core.RowFilter{All: true, Depts: a.Depts, Fields: a.Fields, Self: true}) {
		t.Fatal("redundant restrictions do not affect a full grant")
	}
	if equalScope(all, &core.RowFilter{Self: true, Fields: a.Fields}) {
		t.Fatal("personal limits and an all-rows grant must remain distinct")
	}
}
