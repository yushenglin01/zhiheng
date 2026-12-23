package office

import (
	"fmt"
	"regexp"
	"strings"
)

// A small, non-executable subset shared by the team viewer and Office exports.
// Unknown syntax stays literal. No HTML, external content or URI is evaluated.
type BriefBlock struct {
	Kind string     `json:"kind"`
	Text string     `json:"text,omitempty"`
	Rows [][]string `json:"rows,omitempty"`
}

var boldText = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
var inlineCode = regexp.MustCompile("\x60([^\x60\n]+)\x60")
var heading = regexp.MustCompile(`^(#{1,4})[ \t]+(.+)$`)

func cells(line string) []string {
	if !strings.Contains(line, "|") || strings.Contains(line, `\|`) {
		return nil
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), "|"), "|"), "|")
	if len(parts) < 2 || len(parts) > 12 {
		return nil
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func briefTable(lines []string) [][]string {
	if len(lines) < 3 {
		return nil
	}
	headers, markers := cells(lines[0]), cells(lines[1])
	if len(headers) == 0 || len(headers) != len(markers) {
		return nil
	}
	for _, marker := range markers {
		if !separator.MatchString(marker) {
			return nil
		}
	}
	rows := [][]string{headers}
	for _, line := range lines[2:] {
		row := cells(line)
		if len(row) != len(headers) {
			break
		}
		rows = append(rows, row)
	}
	if len(rows) < 2 {
		return nil
	}
	return rows
}

func BriefBlocks(text string) []BriefBlock {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var blocks []BriefBlock
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		b := BriefBlock{Kind: "paragraph", Text: line}
		switch {
		case strings.HasPrefix(line, "```"):
			start := i + 1
			i++
			for i < len(lines) && strings.TrimSpace(lines[i]) != "```" {
				i++
			}
			b.Kind, b.Text = "code", strings.Join(lines[start:i], "\n")
		case heading.MatchString(line):
			m := heading.FindStringSubmatch(line)
			b.Kind, b.Text = "heading", m[2]
			if len(blocks) == 0 && m[1] == "#" {
				b.Kind = "title"
			}
		case strings.HasPrefix(line, "> "):
			b.Kind, b.Text = "quote", strings.TrimSpace(line[2:])
		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			b.Kind, b.Text = "bullet", strings.TrimSpace(line[2:])
		default:
			if rows := briefTable(lines[i:]); len(rows) > 0 {
				b.Kind, b.Rows, b.Text = "table", rows, ""
				i += len(rows)
			}
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func plainBrief(text string) string {
	return inlineCode.ReplaceAllString(boldText.ReplaceAllString(text, "$1"), "$1")
}

func (b BriefBlock) lines() []string {
	switch b.Kind {
	case "code":
		return []string{b.Text}
	case "quote":
		return []string{"“" + plainBrief(b.Text) + "”"}
	case "bullet":
		return []string{"•  " + plainBrief(b.Text)}
	case "table":
		var lines []string
		for _, cells := range b.Rows {
			lines = append(lines, plainBrief(strings.Join(cells, "    |    ")))
		}
		return lines
	default:
		return []string{plainBrief(b.Text)}
	}
}

// Small tables fit a row of fixed-size cells in both output layouts. Fall back
// to normal wrapped paragraphs for wide/long rows so no values are clipped.
func (b BriefBlock) compactGrid() bool {
	if b.Kind != "table" || len(b.Rows) < 2 || len(b.Rows[0]) < 2 || len(b.Rows[0]) > 7 {
		return false
	}
	for _, row := range b.Rows {
		if len(row) != len(b.Rows[0]) {
			return false
		}
		for _, cell := range row {
			width := 0
			for _, ch := range plainBrief(cell) {
				width++
				if ch >= 128 {
					width++
				}
			}
			if width*5+12 > 500/len(row) {
				return false
			}
		}
	}
	return true
}

func BriefReport(title, context, text string) Report {
	r := Report{Title: title, Context: context}
	section := Section{Title: "交付成果"}
	for _, b := range BriefBlocks(text) {
		switch {
		case b.Kind == "title" && len([]rune(b.Text)) <= 50:
			r.Title = plainBrief(b.Text)
		case b.Kind == "heading" && len([]rune(b.Text)) <= 32 && len(r.Sections) < 47:
			if len(section.Brief) > 0 {
				r.Sections = append(r.Sections, section)
			} else if section.Title != "交付成果" {
				section.Brief = []BriefBlock{b}
				continue
			}
			section = Section{Title: plainBrief(b.Text)}
		default:
			section.Brief = append(section.Brief, b)
		}
	}
	if len(section.Brief) > 0 || len(r.Sections) == 0 {
		r.Sections = append(r.Sections, section)
	}
	return r
}

func wordBrief(b *strings.Builder, blocks []BriefBlock) {
	for _, block := range blocks {
		if block.Kind != "table" {
			for _, line := range block.lines() {
				paragraph(b, line, "233455", 21, false)
			}
			continue
		}
		if len(block.Rows) == 0 || len(block.Rows[0]) == 0 {
			continue
		}
		n := len(block.Rows[0])
		width := 9620 / n
		b.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9620" w:type="dxa"/></w:tblPr><w:tblGrid>`)
		for i := 0; i < n; i++ {
			fmt.Fprintf(b, `<w:gridCol w:w="%d"/>`, width)
		}
		b.WriteString(`</w:tblGrid>`)
		for i, row := range block.Rows {
			bg, fg := "FFFFFF", "233455"
			if i == 0 {
				bg, fg = "393FA1", "FFFFFF"
			} else if i%2 == 1 {
				bg = "F1F4FF"
			}
			b.WriteString(`<w:tr>`)
			if i == 0 {
				b.WriteString(`<w:trPr><w:tblHeader/></w:trPr>`)
			}
			for _, cell := range row {
				fmt.Fprintf(b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:shd w:val="clear" w:fill="%s"/></w:tcPr>`, width, bg)
				paragraph(b, plainBrief(cell), fg, 19, i == 0)
				b.WriteString(`</w:tc>`)
			}
			b.WriteString(`</w:tr>`)
		}
		b.WriteString(`</w:tbl><w:p/>`)
	}
}
