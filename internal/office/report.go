package office

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"zhiheng/internal/core"
)

const (
	WordType    = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	ExcelType   = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	sheetMain   = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"
	relNS       = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	packageNS   = "http://schemas.openxmlformats.org/package/2006/relationships"
	sheetNS     = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	declaration = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
)

type Report struct {
	Title, Context string
	Sections       []Section
}

type Section struct {
	Title, Context, Question string
	Notes                    []string
	Result                   *core.Result
	Brief                    []BriefBlock
}

type part struct{ path, mime, content string }

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// All relationship targets and part names are generated locally. Cells and
// paragraphs can contain text or numbers, never active content or formulas.
func pack(parts []part) ([]byte, error) {
	types := `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`
	for _, p := range parts {
		if p.mime != "" {
			types += `<Override PartName="/` + p.path + `" ContentType="` + p.mime + `"/>`
		}
	}
	parts = append(parts, part{"[Content_Types].xml", "", types + "</Types>"}, part{"_rels/.rels", "", `<Relationships xmlns="` + packageNS + `"><Relationship Id="rId1" Type="` + relNS + `/officeDocument" Target="` + parts[0].path + `"/></Relationships>`})
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	size := 0
	for _, p := range parts {
		size += len(p.content)
		if size > 16<<20 {
			return nil, core.Bad("报告超出文件大小限制，请缩小范围")
		}
		f, e := w.Create(p.path)
		if e != nil {
			return nil, e
		}
		if _, e = io.WriteString(f, declaration+p.content); e != nil {
			return nil, e
		}
	}
	if e := w.Close(); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}

func (r Report) Build(format string) ([]byte, error) {
	if len(r.Sections) < 1 || len(r.Sections) > 48 {
		return nil, core.Bad("报告须包含 1 至 48 个已完成的报告章节")
	}
	for _, s := range r.Sections {
		if v := s.Result; v != nil {
			if v.Limited || len(v.Rows) > 500 {
				return nil, core.Bad("明细超过 500 行，请先缩小筛选范围")
			}
			if len(v.Metrics) < 1 || len(v.Metrics) > 8 {
				return nil, core.Conflict
			}
		}
	}
	switch format {
	case "pdf":
		return r.pdf()
	case "pptx":
		return r.slides()
	case "docx":
		return r.word()
	case "xlsx":
		return r.excel()
	}
	return nil, core.Bad("请选择 Word、Excel、PowerPoint 或 PDF 格式")
}

func metricHeading(m core.Metric) string {
	if m.Unit == "" {
		return m.Name
	}
	return m.Name + "（" + m.Unit + "）"
}

func groupLabel(row core.Row, group string) string {
	if row[group] == nil {
		return "未填写"
	}
	return fmt.Sprint(row[group])
}

func numeric(v any) (string, bool) {
	if value, ok := v.(json.Number); ok {
		raw := value.String()
		if _, err := value.Float64(); err == nil && json.Valid([]byte(raw)) {
			return raw, true
		}
		return "", false
	}
	n, ok := v.(float64)
	if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
		return "", false
	}
	return strconv.FormatFloat(n, 'f', -1, 64), true
}

func (s Section) facts() []string {
	if s.Brief != nil {
		var lines []string
		for _, b := range s.Brief {
			lines = append(lines, b.lines()...)
		}
		return lines
	}
	lines := []string{s.Context, "问题　" + s.Question}
	if r := s.Result; r != nil {
		lines = append(lines, r.Plan.From+" 至 "+r.Plan.To+"　·　"+r.Scope+"　·　"+r.SourceName+fmt.Sprintf(" v%d", r.Version))
		if r.Plan.FilterBy != "" {
			lines = append(lines, "筛选　"+r.Plan.FilterBy+" = "+r.Plan.FilterValue)
		}
		if r.Plan.Group != "" {
			lines = append(lines, fmt.Sprintf("分组　%s　·　%d 行明细", r.Plan.Group, len(r.Rows)))
		}
	}
	return append(lines, s.Notes...)
}
