package office

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"zhiheng/internal/core"
)

func TestBusinessWorkbook(t *testing.T) {
	names := []core.Dimension{{Key: "c2", Name: "销售大区"}}
	r := core.Result{
		Plan: core.Plan{Source: 5, From: "2026-12-19", To: "2026-12-25", Group: "c2", FilterBy: "c2", FilterValue: "A&B"}, Scope: "本部门", SourceName: "区域销售", Version: 8,
		Metrics: []core.Metric{{Name: "支付净额", Key: "net", Unit: "元", Aliases: "收入", Note: "已扣退款"}, {Name: "转化率", Key: "conversion", Unit: "%"}},
		Rows:    []core.Row{{"c2": "=SUM(A1)", "net": json.Number("999.91"), "conversion": json.Number("83.75")}},
		Total:   core.Row{"net": json.Number("999.91"), "conversion": json.Number("83.75")},
	}
	old := r
	old.Total = core.Row{"net": json.Number("1100.12"), "conversion": json.Number("80.7")}
	old.Plan.From, old.Plan.To = "2026-12-12", "2026-12-18"
	content, e := AnalyticsWorkbook("周报 <销售>", names, []core.Result{r}, []core.Result{old}, []string{"一", "二", "三"})
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if e != nil {
		t.Fatal(e)
	}
	for _, part := range z.File {
		f, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || xml.Unmarshal(b, new(any)) != nil {
			t.Fatal("invalid workbook XML", part.Name)
		}
		if part.Name == "xl/worksheets/sheet1.xml" {
			for _, fragment := range []string{"知衡 · 智能报表", "本部门", "2026-12-12", "-100.21000000", "3.05000000", "已扣退款", "销售大区 = A&amp;B", "百分点"} {
				if !strings.Contains(string(b), fragment) {
					t.Fatal(fragment)
				}
			}
			if strings.Contains(string(b), "数字员工") {
				t.Fatal("workflow metadata in BI report")
			}
		}
		if strings.Contains(string(b), "<f>") {
			t.Fatal("input executed as formula")
		}
	}
	table, e := ReadHistory("old.XLSX", content, 1, 1)
	if e != nil || len(table.Sheets) != 3 || table.Sheets[0] != "报表概览" || !strings.Contains(table.Sheets[1], "本期") || !strings.Contains(table.Sheets[2], "前期") {
		t.Fatal(table, e)
	}
	if !slices.Equal(table.Header, []string{"销售大区", "支付净额（元）", "转化率（%）"}) || len(table.Rows) != 2 || !slices.Equal(table.Rows[1], []string{"=SUM(A1)", "999.91", "83.75"}) || table.Cached {
		t.Fatal(table)
	}
	tab := analyticsTab(1, false, "'*:?\\[]/"+strings.Repeat("📊", 32))
	if len(utf16.Encode([]rune(tab))) > 31 || strings.ContainsAny(tab, "'[]*?/\\:") {
		t.Fatal(tab)
	}
	r.Limited = true
	if _, e = AnalyticsWorkbook("周报", names, []core.Result{r}, nil, nil); e == nil {
		t.Fatal("incomplete workbook")
	}
}

func historyFixture(t *testing.T, cell, rel string, extra ...part) []byte {
	t.Helper()
	parts := []part{
		{"xl/workbook.xml", sheetMain, `<workbook xmlns:r="urn:test"><workbookPr date1904="1"/><sheets><sheet name="隐藏" state="hidden" r:id="h"/><sheet name="历史表" r:id="r1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", "", `<Relationships><Relationship Id="r1" ` + rel + `/></Relationships>`},
		{"xl/sharedStrings.xml", "", `<sst><si><r><t>转化</t></r><r><t>率</t></r></si></sst>`},
		{"xl/styles.xml", "", `<styleSheet><cellXfs><xf numFmtId="0"/><xf numFmtId="10"/></cellXfs></styleSheet>`},
		{"xl/worksheets/sheet1.xml", "", `<worksheet><sheetData><row r="2"><c r="A2" t="s"><v>0</v></c></row><row r="3">` + cell + `</row></sheetData></worksheet>`},
	}
	b, e := pack(append(parts, extra...))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestReadOfflineHistory(t *testing.T) {
	const rel = `Target="worksheets/sheet1.xml"`
	const cell = `<c r="A3" s="1"><f>1/3</f><v>0.3145</v></c>`
	b := historyFixture(t, cell, rel)
	v, e := ReadHistory("report.xlsx", b, 0, 2)
	if e != nil || len(v.Sheets) != 1 || v.Header[0] != "转化率" || v.Rows[0][0] != "31.45000000%" || !v.Cached || !v.Date1904 {
		t.Fatal(v, e)
	}
	for name, data := range map[string][]byte{
		"external":          historyFixture(t, cell, `Target="https://example.invalid/never" TargetMode="External"`),
		"macro":             historyFixture(t, cell, rel, part{"xl/vbaProject.bin", "", "X"}),
		"missing value":     historyFixture(t, `<c r="A3"><f>2</f></c>`, rel),
		"invalid reference": historyFixture(t, `<c r="A2"><v>1</v></c>`, rel),
		"error value":       historyFixture(t, `<c r="A3" t="e"><v>#DIV/0!</v></c>`, rel),
		"unknown string":    historyFixture(t, `<c r="A3" t="s"><v>7</v></c>`, rel),
		"bad percent":       historyFixture(t, `<c r="A3" s="1"><v>1e-1000000</v></c>`, rel),
	} {
		if _, e := ReadHistory("report.xlsx", data, 0, 2); e == nil {
			t.Error(name)
		}
	}
	if boundedHistoryXML([]byte("<!DOCTYPE a><a/>")) || boundedHistoryXML([]byte(strings.Repeat("<a>", 65)+strings.Repeat("</a>", 65))) {
		t.Fatal("unexpected XML shape")
	}
	text := []byte("\ufeff说明\n渠道,收入\n广告,123.4\n")
	if v, e = ReadHistory("report.csv", text, 0, 2); e != nil || len(v.Rows) != 1 || v.Rows[0][1] != "123.4" {
		t.Fatal(v, e)
	}
	for _, file := range []string{"report.xls", "report.xlsm", "file.exe"} {
		if _, e = ReadHistory(file, b, 0, 1); e == nil {
			t.Error(file)
		}
	}
	if _, e = ReadHistory("report.csv", []byte("a,b\n"+strings.Repeat("1,2\n", 502)), 0, 1); e == nil {
		t.Fatal("too many rows")
	}
}
