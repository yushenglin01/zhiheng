package office

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"zhiheng/internal/analytics"
)

func TestInsightWorkbook(t *testing.T) {
	ref := analytics.Ref{ID: 3, Version: 22}
	p := analytics.Plan{Design: analytics.Design{Title: "经营分析 <演示>"}, Sources: []analytics.Ref{ref}}
	ss := []analytics.Source{{Ref: ref, Name: "=raw()"}}
	m := analytics.Movement{Key: "rate", Name: "回报率", Unit: "%", Current: json.Number("111"), Previous: json.Number("136"), Delta: json.Number("-25")}
	i := analytics.Insight{Main: m, Metrics: []analytics.Movement{m}, Policy: analytics.Policy{Metric: "rate", Limit: 10}, Scope: "华东", Status: "alert", Drivers: []analytics.Breakdown{{Name: "渠道/广告", Mode: "rate", Mix: json.Number("-35"), Within: json.Number("10"), Rows: []analytics.Driver{{Label: "=CMD()", Effect: json.Number("-72")}}}}, Outlook: analytics.Outlook{Future: []analytics.ForecastPoint{{Day: "2026-12-30", Value: 110, Low: 85, High: 135, Tests: 7, MAE: 3.25}}}}
	data, e := InsightWorkbook(p, ss, i)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		t.Fatal(e)
	}
	var text string
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		d, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(f.Name, ".xml") {
			if err = xml.Unmarshal(d, new(any)); err != nil {
				t.Fatal(f.Name, err)
			}
		}
		text += string(d)
	}
	for _, want := range []string{"=CMD()", "华东", "v22", "<v>-35</v>", "<v>-25</v>", "<v>3.25</v>", "<v>110</v>", "实际与预测", "渠道·广告"} {
		if !strings.Contains(text, want) {
			t.Error("missing", want)
		}
	}
	if strings.Contains(text, "<f>") {
		t.Fatal("formula injection")
	}
	ss[0].Version++
	if _, e = InsightWorkbook(p, ss, i); e == nil {
		t.Fatal("mismatched source version")
	}
}
