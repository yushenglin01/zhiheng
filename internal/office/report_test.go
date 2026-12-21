package office

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"zhiheng/internal/core"
)

func TestReport(t *testing.T) {
	v := &core.Result{
		Plan:  core.Plan{From: "2026-12-13", To: "2026-12-19", Group: "channel", FilterBy: "app", FilterValue: "A&B"},
		Scope: "华东运营", SourceName: "消费 <A>", Metrics: []core.Metric{{Key: "revenue", Name: "收入", Unit: "元"}, {Key: "roi", Name: "ROI", Unit: "%"}},
		Rows:  []core.Row{{"channel": "=1+2", "revenue": -140.15, "roi": nil}},
		Total: core.Row{"revenue": -140.15, "roi": 105.25},
	}
	r := Report{Title: "经营 <摘要> & 周报", Context: "复核后", Sections: []Section{
		{Title: "数据摘要", Context: "指标员", Question: "按渠道呢", Result: v},
		{Title: "复核", Context: "知识库", Question: "ROI 口径", Notes: []string{"回复含 <a> 与 &", strings.Repeat("原文", 400) + "结尾"}},
	}}
	for _, format := range []string{"xlsx", "docx", "pptx"} {
		raw, e := r.Build(format)
		if e != nil {
			t.Fatal(e)
		}
		z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if e != nil {
			t.Fatal(e)
		}
		found := false
		for _, p := range z.File {
			f, e := p.Open()
			if e != nil {
				t.Fatal(e)
			}
			b, e := io.ReadAll(f)
			f.Close()
			if e != nil {
				t.Fatal(e)
			}
			if e = xml.Unmarshal(b, new(any)); e != nil {
				t.Fatalf("invalid %s: %v", p.Name, e)
			}
			s := string(b)
			if strings.Contains(s, "TargetMode") || strings.Contains(s, "<f>") || strings.Contains(s, "<f ") {
				t.Fatalf("unexpected active content in %s", p.Name)
			}
			if p.Name == "xl/worksheets/sheet2.xml" {
				found = true
				for _, value := range []string{`t="inlineStr"><is><t xml:space="preserve">=1+2`, `t="n"><v>105.25`, `t="n"><v>-140.15`, `ROI（%）`} {
					if !strings.Contains(s, value) {
						t.Fatalf("expected %q", value)
					}
				}
				if strings.Contains(s, `r="C3"`) {
					t.Fatal("empty value should remain blank")
				}
			}
		}
		if format == "xlsx" && !found {
			t.Fatal("missing details")
		}
		if format == "docx" || format == "pptx" {
			var plain string
			if format == "docx" {
				plain, e = ReadDOCX(raw)
			} else {
				plain, e = readParts(raw, true)
			}
			if e != nil {
				t.Fatal(e)
			}
			for _, token := range []string{"华东运营", "A&B", "=1+2", "105.25", "-140.15", "—", "回复含 <a> 与 &", "结尾", r.Title} {
				if !strings.Contains(plain, token) {
					t.Fatalf("missing %q", token)
				}
			}
		}
	}
	v.Limited = true
	if _, e := r.Build("xlsx"); e == nil {
		t.Fatal("limited input was accepted")
	}
	v.Limited = false
	if _, e := r.Build("html"); e == nil {
		t.Fatal("unexpected format")
	}
}
