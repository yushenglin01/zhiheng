package office

import (
	"fmt"
	"strconv"
	"strings"
	"zhiheng/internal/core"
)

func paragraph(b *strings.Builder, s, color string, size int, bold bool) {
	b.WriteString(`<w:p><w:pPr>`)
	if bold && size >= 26 {
		b.WriteString(`<w:keepNext/>`)
	}
	b.WriteString(`<w:spacing w:before="80" w:after="90"/></w:pPr><w:r><w:rPr><w:rFonts w:ascii="Calibri" w:eastAsia="Microsoft YaHei"/>`)
	if bold {
		b.WriteString(`<w:b/>`)
	}
	fmt.Fprintf(b, `<w:color w:val="%s"/><w:sz w:val="%d"/></w:rPr>`, color, size)
	for i, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if i > 0 {
			b.WriteString(`<w:br/>`)
		}
		b.WriteString(`<w:t xml:space="preserve">` + escape(line) + `</w:t>`)
	}
	b.WriteString(`</w:r></w:p>`)
}

func wordNumber(row core.Row, m core.Metric) string {
	n, ok := row[m.Key].(float64)
	if !ok {
		return "—"
	}
	if v, numericOK := numeric(n); numericOK {
		if m.Unit == "%" || m.Unit == "元" || strings.Contains(v, ".") {
			return strconv.FormatFloat(n, 'f', 2, 64)
		}
		return v
	}
	return "—"
}

func wordTable(b *strings.Builder, r *core.Result, metrics []core.Metric) {
	b.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9620" w:type="dxa"/><w:tblCellMar><w:left w:w="80" w:type="dxa"/><w:right w:w="80" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	width := 9620 / (len(metrics) + 1)
	for i := 0; i <= len(metrics); i++ {
		fmt.Fprintf(b, `<w:gridCol w:w="%d"/>`, width)
	}
	b.WriteString(`</w:tblGrid>`)
	row := func(index int, label string, values core.Row) {
		bg, fg := "FFFFFF", "243153"
		if index == 0 {
			bg, fg = "393FA1", "FFFFFF"
		} else if index == 1 {
			bg, fg = "E7EBFF", "303AA0"
		} else if index%2 == 0 {
			bg = "F6F8FC"
		}
		b.WriteString(`<w:tr><w:trPr><w:cantSplit/>`)
		if index == 0 {
			b.WriteString(`<w:tblHeader/>`)
		}
		b.WriteString(`</w:trPr>`)
		cell := func(text string) {
			fmt.Fprintf(b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:shd w:val="clear" w:fill="%s"/></w:tcPr>`, width, bg)
			paragraph(b, text, fg, 19, index <= 1)
			b.WriteString(`</w:tc>`)
		}
		cell(label)
		for _, m := range metrics {
			if index == 0 {
				cell(metricHeading(m))
			} else {
				cell(wordNumber(values, m))
			}
		}
		b.WriteString(`</w:tr>`)
	}
	row(0, "统计范围", nil)
	row(1, "合计", r.Total)
	if k := r.Plan.Group; k != "" {
		for j, record := range r.Rows {
			row(j+2, groupLabel(record, k), record)
		}
	}
	b.WriteString(`</w:tbl><w:p/>`)
}

func (r Report) word() ([]byte, error) {
	var b strings.Builder
	b.WriteString(`<w:document xmlns:w="` + WordNamespace + `"><w:body>`)
	label := "知衡    /    工作流报告"
	if len(r.Sections) > 0 && r.Sections[0].Brief != nil {
		label = "知衡    /    团队交付"
	}
	paragraph(&b, label, "4948C8", 21, true)
	paragraph(&b, r.Title, "162342", 39, true)
	paragraph(&b, r.Context, "566786", 19, false)
	for i, s := range r.Sections {
		if s.Brief != nil {
			paragraph(&b, s.Title, "373DA1", 27, true)
			wordBrief(&b, s.Brief)
			continue
		}
		paragraph(&b, fmt.Sprintf("%02d   %s", i+1, s.Title), "373DA1", 27, true)
		for j, text := range s.facts() {
			if j == 0 {
				paragraph(&b, text, "64718A", 19, false)
			} else {
				paragraph(&b, text, "233455", 21, false)
			}
		}
		if v := s.Result; v != nil {
			for first := 0; first < len(v.Metrics); first += 4 {
				wordTable(&b, v, v.Metrics[first:min(first+4, len(v.Metrics))])
			}
		}
	}
	paragraph(&b, "本报告按下载人的授权范围生成，请遵守内部资料管理要求。", "52698A", 18, false)
	b.WriteString(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134" w:header="708" w:footer="708" w:gutter="0"/></w:sectPr></w:body></w:document>`)
	return pack([]part{{"word/document.xml", wordMain, b.String()}})
}
