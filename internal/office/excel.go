package office

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/core"
)

const xlsxStyles = `<styleSheet xmlns="` + sheetNS + `">
<fonts count="3">
<font><sz val="11"/><color rgb="FF273453"/><name val="Microsoft YaHei"/></font>
<font><b/><sz val="11"/><color rgb="FFFFFFFF"/><name val="Microsoft YaHei"/></font>
<font><b/><sz val="11"/><color rgb="FF303B99"/><name val="Microsoft YaHei"/></font>
</fonts>
<fills count="4"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FF4146AE"/><bgColor indexed="64"/></patternFill></fill>
<fill><patternFill patternType="solid"><fgColor rgb="FFEBEEFF"/><bgColor indexed="64"/></patternFill></fill></fills>
<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>
<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
<cellXfs count="5">
<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>
<xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFill="1" applyFont="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>
<xf numFmtId="0" fontId="2" fillId="3" borderId="0" xfId="0" applyFill="1" applyFont="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>
<xf numFmtId="4" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1" applyAlignment="1"><alignment vertical="center"/></xf>
<xf numFmtId="4" fontId="2" fillId="3" borderId="0" xfId="0" applyNumberFormat="1" applyFill="1" applyFont="1" applyAlignment="1"><alignment vertical="center"/></xf>
</cellXfs>
<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`

type sheet struct {
	strings.Builder
	row int
}

func startSheet(labels int, detail bool) *sheet {
	s := new(sheet)
	s.WriteString(`<worksheet xmlns="` + sheetNS + `"><sheetViews><sheetView workbookViewId="0">`)
	width := 98
	if detail {
		width = 24
		s.WriteString(`<pane ySplit="2" topLeftCell="A3" activePane="bottomLeft" state="frozen"/>`)
	}
	fmt.Fprintf(s, `</sheetView></sheetViews><cols><col min="1" max="1" width="28" customWidth="1"/><col min="2" max="%d" width="%d" customWidth="1"/></cols><sheetData>`, labels+1, width)
	return s
}
func (s *sheet) line(height int) {
	if s.row > 0 {
		s.WriteString("</row>")
	}
	s.row++
	fmt.Fprintf(s, `<row r="%d" ht="%d" customHeight="1">`, s.row, height)
}
func (s *sheet) finish() string {
	s.WriteString(`</row></sheetData></worksheet>`)
	return s.String()
}

var xmlToken = regexp.MustCompile(`_[xX][0-9A-Fa-f]{4}_`)

func (s *sheet) text(col int, value string, style int) {
	// inlineStr keeps =, +, - and @ prefixes literal in the workbook.
	value = xmlToken.ReplaceAllStringFunc(value, func(v string) string { return "_x005F" + v })
	fmt.Fprintf(s, `<c r="%c%d" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, 'A'+col, s.row, style, escape(value))
}
func (s *sheet) note(label, value string, style int) {
	for {
		runes := []rune(value)
		i := min(len(runes), 480)
		if i < len(runes) {
			value = string(runes[:i])
		}
		height := max(30, min(402, 20*(1+utf8.RuneCountInString(value)/44+strings.Count(value, "\n"))+10))
		s.line(height)
		s.text(0, label, style)
		s.text(1, value, style)
		if i == len(runes) {
			break
		}
		label, value = "续", string(runes[i:])
	}
}

func detailSheet(r *core.Result) string {
	return detailForGroup(r, "统计范围")
}

func detailForGroup(r *core.Result, group string) string {
	s := startSheet(len(r.Metrics), true)
	s.line(42)
	s.text(0, group, 1)
	for j, m := range r.Metrics {
		s.text(j+1, metricHeading(m), 1)
	}
	record := func(label string, v core.Row, total bool) {
		s.line(max(26, min(400, 20+18*(utf8.RuneCountInString(label)/12))))
		style := 0
		if total {
			style = 2
		}
		s.text(0, label, style)
		for i, m := range r.Metrics {
			value, ok := numeric(v[m.Key])
			if !ok {
				continue
			}
			numberStyle := style
			if m.Unit == "元" || m.Unit == "%" {
				numberStyle = 3
				if total {
					numberStyle = 4
				}
			}
			fmt.Fprintf(s, `<c r="%c%d" s="%d" t="n"><v>%s</v></c>`, 'B'+i, s.row, numberStyle, value)
		}
	}
	record("合计", r.Total, true)
	if key := r.Plan.Group; key != "" {
		for _, row := range r.Rows {
			record(groupLabel(row, key), row, false)
		}
	}
	return s.finish()
}

func (r Report) excel() ([]byte, error) {
	content := startSheet(1, false)
	content.note("知衡 · 工作流报告", r.Title, 1)
	content.note("生成信息", r.Context, 0)
	names := []string{"报告"}
	tables := []string{""}
	for j, block := range r.Sections {
		caption := fmt.Sprintf("任务 %02d", j+1)
		content.note(caption, block.Title, 2)
		for i, text := range block.facts() {
			label := "说明"
			if i == 0 {
				label = "数字员工"
			} else if i == 1 {
				label = "任务内容"
			}
			content.note(label, text, 0)
		}
		for _, note := range block.Notes {
			for _, t := range markdownTables(note) {
				if len(tables) >= 64 {
					return nil, core.Bad("工作表过多，请缩小范围")
				}
				names = append(names, fmt.Sprintf("表格%02d", len(tables)))
				tables = append(tables, textSheet(t))
			}
		}
		if block.Result != nil {
			name := fmt.Sprintf("数据%02d", j+1)
			content.note("明细工作表", name+"　·　"+block.Result.Title, 0)
			names = append(names, name)
			tables = append(tables, detailSheet(block.Result))
		}
	}
	content.note("内部资料", "本报告按下载人的授权范围生成，请遵守内部资料管理要求。", 2)
	tables[0] = content.finish()
	return workbook(names, tables)
}
func workbook(names, tables []string) ([]byte, error) {
	const styles = "application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"
	const sheetType = "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"
	parts := []part{{"xl/workbook.xml", sheetMain, ""}, {"xl/styles.xml", styles, xlsxStyles}}
	book := `<workbook xmlns="` + sheetNS + `" xmlns:r="` + relNS + `"><bookViews><workbookView/></bookViews><sheets>`
	rels := `<Relationships xmlns="` + packageNS + `"><Relationship Id="styles" Type="` + relNS + `/styles" Target="styles.xml"/>`
	for i, name := range names {
		path := fmt.Sprintf("worksheets/sheet%d.xml", i+1)
		book += fmt.Sprintf(`<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escape(name), i+1, i+1)
		rels += fmt.Sprintf(`<Relationship Id="rId%d" Type="%s/worksheet" Target="%s"/>`, i+1, relNS, path)
		parts = append(parts, part{"xl/" + path, sheetType, tables[i]})
	}
	parts[0].content = book + "</sheets></workbook>"
	parts = append(parts, part{"xl/_rels/workbook.xml.rels", "", rels + "</Relationships>"})
	return pack(parts)
}
