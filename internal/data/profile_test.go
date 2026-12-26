package data

import (
	"fmt"
	"strings"
	"testing"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func mustBusinessSnapshot(t *testing.T, text string) Snapshot {
	t.Helper()
	s, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapshotProfileAndGrain(t *testing.T) {
	const head = "stat_day,dept,user_id,v1,pay_status\n"
	s := mustBusinessSnapshot(t, head+"20261225,秘密部门,20261101,12345,paid\n20261219,华东,20261102,,failed\n20261223,华东,20261103,33,sensitive@example.net")
	if s.Columns[0].Type != "date" || s.Columns[2].Type != "number" {
		t.Fatalf("compact dates and identifiers confused: %v", s.Columns)
	}
	p, e := Describe(s)
	if e != nil || p.Rows != 3 || p.Fields[0].First != "2026-12-19" || p.Fields[0].Last != "2026-12-25" || p.Fields[3].Empty != 1 || p.Fields[1].Distinct != 2 || !p.Fields[4].Other || strings.Join(p.Fields[4].States, ",") != "failed,paid" {
		t.Fatal(p, e)
	}
	for _, value := range []string{"秘密部门", "@example.net", "12345", "20261103"} {
		if strings.Contains(core.JSON(p), value) {
			t.Fatalf("sample leaked: %s", value)
		}
	}
	spec := core.Spec{Date: "c0", Dept: "c1", Business: &core.Business{UniqueBy: []string{"c0", "c1"}}, Metrics: []core.Metric{{Name: "金额", Key: "amount", Field: "c3", Agg: "sum", Level: "admin"}}}
	_, lo, hi, e := Encode(s, spec)
	if e != nil || lo != "2026-12-19" || hi != "2026-12-25" {
		t.Fatal(lo, hi, e)
	}
	dupe := mustBusinessSnapshot(t, head+"20261225,华东,01,710,paid\n2026-12-25,华东,02,920,failed")
	if _, _, _, e = Encode(dupe, spec); e == nil || !strings.Contains(e.Error(), "重复") {
		t.Fatal("equivalent day keys accepted", e)
	}
	spec.Business.UniqueBy = []string{"c3"}
	if _, _, _, e = Encode(s, spec); e == nil || !strings.Contains(e.Error(), "为空") {
		t.Fatal("blank key accepted", e)
	}
	spec.Business = nil
	if _, _, _, e = Encode(dupe, spec); e != nil {
		t.Fatal("old snapshot should remain compatible", e)
	}
}
func TestProfileCardinalityLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("dt,channel\n")
	for i := 0; i <= distinctCap; i++ {
		fmt.Fprintf(&b, "20261225,row-%d\n", i)
	}
	p, e := Describe(mustBusinessSnapshot(t, b.String()))
	if e != nil || !p.Fields[1].Capped || p.Fields[1].Distinct != distinctCap || p.Rows != distinctCap+1 {
		t.Fatal(e, p)
	}
}
func TestKeyMultiplicity(t *testing.T) {
	l := mustBusinessSnapshot(t, "dt,c\n20261219,A\n20261219,A\n20261220,B\n20261220,")
	r := mustBusinessSnapshot(t, "day,k\n2026-12-19,A\n2026-12-19,A\n2026-12-19,A\n2026-12-21,B")
	keys := []string{"c0", "c1"}
	result, e := CheckRelationship(l, r, keys, keys)
	want := Relationship{LeftKeys: 2, RightKeys: 2, LeftOnly: 1, RightOnly: 1, MissingLeft: 1, LeftRepeats: 1, RightRepeats: 1, Multiplying: 1, Joined: 6}
	if e != nil || result != want {
		t.Fatal(result, e)
	}
	for _, bad := range [][]string{nil, {"c0"}, {"c1", "c1"}, {"c2", "c0"}} {
		if _, e = CheckRelationship(l, r, keys, bad); e == nil {
			t.Fatal("unverified key pair", bad)
		}
	}
}
func TestWarehouseCatalogConstraints(t *testing.T) {
	for _, k := range []string{"mysql", "mariadb", "clickhouse"} {
		target := config.PGTarget{Host: "private", Port: 3306, Database: "sales", Engine: k}
		req := CatalogRequest{Schema: target.Database, Kind: k, Table: "sales_daily"}
		sql, e := warehouseCatalogSQL(target, req)
		if e != nil || !strings.HasPrefix(sql, "SELECT ") || !strings.HasSuffix(sql, " LIMIT 201") || !strings.Contains(sql, "sales_daily") {
			t.Fatal(sql, e)
		}
		if k == "clickhouse" && (!strings.Contains(sql, "'index'") || strings.Contains(sql, "'primary'")) {
			t.Fatal("sorting key cannot promise uniqueness")
		}
		for _, x := range []string{"a.b", "other-table", "a b", "sales;", "a'b", "*"} {
			req.Table = x
			if _, e := warehouseCatalogSQL(target, req); e == nil {
				t.Fatal("invalid table accepted", x)
			}
		}
		req.Table = ""
		req.Schema = "another"
		if _, e := warehouseCatalogSQL(target, req); e == nil {
			t.Fatal("database changed")
		}
	}
	var page CatalogPage
	for i := 0; i <= 200; i++ {
		page.add(CatalogEntry{Name: "sales", Comment: " ok\n note "})
	}
	if !page.Limited || len(page.Entries) != 200 || page.Entries[0].Comment != "ok note" {
		t.Fatal("catalog bound")
	}
}
