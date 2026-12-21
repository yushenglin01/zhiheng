package data

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"testing"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func model() core.Spec {
	return core.Spec{Date: "c0", Dept: "c1", Metrics: []core.Metric{{Key: "gross", Name: "金额", Field: "c3", Agg: "sum", Level: "member"}}}
}
func TestReadAndEncode(t *testing.T) {
	raw := []byte("\ufeff日期,部门,城市,金额\r\n2025-02-01, 华东 ,001,10.23\r\n2025-01-31T19:23:00Z,华南,\"南,区\",\r\n2025-01-01,华北,黑河,-25\r\n")
	snap, e := Parse(raw)
	if e != nil || snap.Rows != 3 || snap.Columns[0].Name != "日期" || snap.Columns[2].Type != "text" || snap.Columns[3].Type != "number" {
		t.Fatal(e, snap.Columns)
	}
	b, lo, hi, e := Encode(snap, model())
	if e != nil || lo != "2025-01-01" || hi != "2025-02-01" {
		t.Fatal(lo, hi, e)
	}
	rows, e := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if e != nil || len(rows) != 4 || rows[1][1] != "D华东" || rows[1][5] != "S001" || rows[2][2] != "T2025-02-01" || rows[2][6] != "" || rows[3][6] != "S-25" {
		t.Fatal(rows, e)
	}
	if strings.Contains(core.JSON(snap), "Raw") {
		t.Fatal("raw snapshot in API")
	}
}
func TestInvalidCSV(t *testing.T) {
	for i, raw := range []string{"", "day,foo\n", "a,b\n1,2", "day,day\n2025-01-01,a", "day,foo\n2025-02-29,a", "day,foo\n2025-01-01", "day,a\n2024-01-01,\x00", "day,a\n2024-01-01,\xff", "day,a\n2024-01-01," + strings.Repeat("a", 2049), strings.Repeat("a,", MaxColumns) + "end\n"} {
		if _, e := Parse([]byte(raw)); e == nil {
			t.Fatal("accepted", i)
		}
	}
	for _, line := range []string{"2025-01-01,,城市,1", "2025-01-01,*,城市,1", ",部门,城市,1"} {
		s, e := Parse([]byte("day,dept,city,sales\n2025-01-01,部门,城市,100\n" + line))
		if e != nil {
			t.Fatal(e)
		}
		if _, _, _, e = Encode(s, model()); e == nil {
			t.Fatal(line)
		}
	}
}
func TestTimestamp(t *testing.T) {
	for v, want := range map[string]string{"2024-02-29": "2024-02-29", "2024-02-29 08:30:00": "2024-02-29", "2024-02-29T23:59:59Z": "2024-03-01", "2024-02-29 23:59:59+00": "2024-03-01", "2023-02-29": "", "2024-01-01 junk": ""} {
		if got := dateOnly(v); got != want {
			t.Fatalf("%s -> %s", v, got)
		}
	}
}
func TestBoundedCopy(t *testing.T) {
	var b bounded
	if n, e := b.Write(make([]byte, MaxBytes+1)); n != 0 || !errors.Is(e, io.ErrShortBuffer) || !b.large {
		t.Fatal(n, e)
	}
}
func TestConfigDoesNotStoreCSV(t *testing.T) {
	in := Input{Name: "test", Kind: "csv", CSV: "sensitive"}
	if strings.Contains(in.Config(), in.CSV) {
		t.Fatal("copy in connection")
	}
	x, e := FromConfig(in.Config())
	if e != nil || x.CSV != "" || x.Name != in.Name {
		t.Fatal(x, e)
	}
	for _, k := range []string{"postgres", "mysql", ""} {
		if _, e := (Input{Name: "data", Kind: k, Alias: "not-registered"}).Read(context.Background(), config.Services{}); e == nil {
			t.Error(k)
		}
	}
}
