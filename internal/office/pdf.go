package office

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf16"
	"zhiheng/internal/core"
)

// PDF Type 0 uses the standard Adobe-GB1 collection supplied by CJK viewers.
// All data is hex encoded as text. No actions, active links or external objects.
func pdfText(s string) string {
	raw := utf16.Encode([]rune(s))
	buf := make([]byte, 2*len(raw))
	for i, v := range raw {
		buf[i*2] = byte(v >> 8)
		buf[i*2+1] = byte(v)
	}
	return hex.EncodeToString(buf)
}
func pdfStream(s string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s), s)
}

const cmap = `/CIDInit /ProcSet findresource begin
12 dict begin begincmap
/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def
/CMapName /ZhUnicode def /CMapType 2 def
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
2 beginbfrange
<0000> <D7FF> <0000>
<E000> <FFFF> <E000>
endbfrange
endcmap CMapName currentdict /CMap defineresource pop end end`

func (r Report) pdf() ([]byte, error) {
	var pages []string
	var b strings.Builder
	y := 0
	page := func() {
		if y < 62 {
			if b.Len() > 0 {
				pages = append(pages, b.String())
				b.Reset()
			}
			y = 765
			fmt.Fprintf(&b, "0.28 0.30 0.78 rg 45 797 505 2 re f\nBT /F1 10 Tf 45 807 Td <%s> Tj ET\n", pdfText(fmt.Sprintf("知衡      /      内部资料                                   第 %d 页", len(pages)+1)))
		}
	}
	add := func(text string, size int, color string) {
		if len(pages) >= 100 {
			return
		}
		page()
		fmt.Fprintf(&b, "%s rg BT /F1 %d Tf 46 %d Td <%s> Tj ET\n", color, size, y, pdfText(text))
		y -= size + 8
	}
	write := func(s string, size int, color string) {
		for _, raw := range strings.Split(s, "\n") {
			var v strings.Builder
			units := 0
			for _, ch := range strings.ReplaceAll(raw, "\t", "    ") {
				if ch < 32 {
					continue
				}
				w := 2
				if ch < 128 {
					w = 1
				}
				if (units+w)*size > 988 {
					add(v.String(), size, color)
					units = 0
					v.Reset()
				}
				units += w
				v.WriteRune(ch)
			}
			add(v.String(), size, color)
		}
	}
	const ink = "0.1 0.14 0.25"
	const blue = "0.22 0.26 0.69"
	// The standard Adobe-GB1 mapping lacks these particular signs. Keep
	// the operation explicit, rather than emitting missing-glyph boxes.
	glyphs := strings.NewReplacer("⌈", "向上取整(", "⌉", ")", "⌊", "向下取整(", "⌋", ")", "•", "-")
	if r.Sections[0].Brief != nil {
		write(glyphs.Replace(r.Title), 20, ink)
		write(strings.ReplaceAll(glyphs.Replace(r.Context), "　·　", "  /  "), 10, ink)
	} else {
		write(r.Title, 20, ink)
		write(r.Context, 10, ink)
	}
	for i, s := range r.Sections {
		y -= 9
		if s.Brief != nil {
			write(glyphs.Replace(s.Title), 14, blue)
			for _, block := range s.Brief {
				if !block.compactGrid() {
					for _, line := range block.lines() {
						write(glyphs.Replace(line), 11, ink)
					}
					continue
				}
				for line, row := range block.Rows {
					if len(pages) >= 100 {
						return nil, core.Bad("PDF 超过 100 页，请缩小范围")
					}
					page()
					bg, fg := "0.96 0.97 1", ink
					if line == 0 {
						bg, fg = blue, "1 1 1"
					} else if line%2 == 1 {
						bg = "0.91 0.93 1"
					}
					fmt.Fprintf(&b, "%s rg 46 %d 500 22 re f\n", bg, y-7)
					for j, val := range row {
						fmt.Fprintf(&b, "%s rg BT /F1 10 Tf %d %d Td <%s> Tj ET\n", fg, 52+j*500/len(row), y, pdfText(glyphs.Replace(plainBrief(val))))
					}
					y -= 22
				}
			}
			if len(pages) >= 100 {
				return nil, core.Bad("PDF 超过 100 页，请缩小范围")
			}
			continue
		}
		write(fmt.Sprintf("%02d    %s", i+1, s.Title), 14, blue)
		for _, v := range s.facts() {
			write(v, 11, ink)
		}
		if v := s.Result; v != nil {
			headings := []string{"统计范围"}
			for _, m := range v.Metrics {
				headings = append(headings, metricHeading(m))
			}
			write(strings.Join(headings, "    |    "), 11, blue)
			data := func(label string, row core.Row) {
				fields := []string{label}
				for _, m := range v.Metrics {
					fields = append(fields, wordNumber(row, m))
				}
				write(strings.Join(fields, "    |    "), 11, ink)
			}
			data("合计", v.Total)
			if v.Plan.Group != "" {
				for _, row := range v.Rows {
					data(groupLabel(row, v.Plan.Group), row)
				}
			}
		}
		if len(pages) >= 100 {
			return nil, core.Bad("PDF 超过 100 页，请缩小范围")
		}
	}
	pages = append(pages, b.String())
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "",
		"<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [4 0 R] /ToUnicode 5 0 R >>",
		"<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /FontDescriptor 6 0 R /DW 1000 /W [1 95 500] >>", pdfStream(cmap),
		"<< /Type /FontDescriptor /FontName /STSong-Light /Flags 6 /FontBBox [-25 -254 1000 880] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 700 /StemV 80 >>"}
	var kids []string
	for _, page := range pages {
		n := len(objs) + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", n))
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", n+1), pdfStream(page))
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pages), strings.Join(kids, " "))
	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, obj := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, v := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", v)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, start)
	return out.Bytes(), nil
}
