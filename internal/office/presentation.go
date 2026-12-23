package office

import (
	"fmt"
	"math"
	"strings"
	"zhiheng/internal/core"
)

// All positions use points on a 16:9 page. The generated slide is made
// of native text and shapes, with no embedded code, preview service or URL.
const (
	PowerPointType = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	pptType        = "application/vnd.openxmlformats-officedocument.presentationml."
	drawingNS      = "http://schemas.openxmlformats.org/drawingml/2006/main"
	pptNS          = ` xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="` + drawingNS + `" xmlns:r="` + relNS + `"`
	treeOpen       = `<p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
	brand          = "4C50DB"
	ink            = "191F36"
	muted          = "53617E"
)

type slide struct {
	xml strings.Builder
	seq int
}

func (p *slide) shape(x, y, w, h int, fill, label string) {
	p.seq++
	fmt.Fprintf(&p.xml, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s %d"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom>`, p.seq+1, label, p.seq, x*12700, y*12700, w*12700, h*12700)
	if fill != "" {
		p.xml.WriteString(solid(fill))
	} else {
		p.xml.WriteString("<a:noFill/>")
	}
	p.xml.WriteString(`<a:ln><a:noFill/></a:ln></p:spPr>`)
}
func solid(c string) string { return `<a:solidFill><a:srgbClr val="` + c + `"/></a:solidFill>` }
func (p *slide) rect(x, y, w, h int, c string) {
	if w > 0 && h > 0 {
		p.shape(x, y, w, h, c, "矩形")
		p.xml.WriteString("</p:sp>")
	}
}
func (p *slide) text(x, y, w, h, size int, color, s string, bold bool) {
	if s == "" {
		return
	}
	p.shape(x, y, w, h, "", "文本")
	p.xml.WriteString(`<p:txBody><a:bodyPr wrap="square" lIns="0" tIns="0" rIns="0" bIns="0" anchor="ctr"><a:normAutofit/></a:bodyPr><a:lstStyle/>`)
	for _, line := range strings.Split(s, "\n") {
		fmt.Fprintf(&p.xml, `<a:p><a:pPr algn="l"><a:lnSpc><a:spcPct val="107000"/></a:lnSpc></a:pPr><a:r><a:rPr lang="zh-CN" sz="%d" b="%t">%s<a:latin typeface="Aptos"/><a:ea typeface="Microsoft YaHei"/><a:cs typeface="Arial"/></a:rPr><a:t>%s</a:t></a:r><a:endParaRPr lang="zh-CN"/></a:p>`, size*100, bold, solid(color), escape(line))
	}
	p.xml.WriteString("</p:txBody></p:sp>")
}
func (p *slide) page(title, context string, num int) {
	p.rect(0, 0, 960, 6, brand)
	p.text(44, 26, 870, 42, 24, ink, title, true)
	p.text(44, 68, 870, 32, 12, muted, context, false)
	p.rect(44, 488, 872, 1, "E5E8F1")
	p.text(44, 495, 780, 30, 11, muted, "知衡    /    业务报告", false)
	p.text(870, 495, 46, 30, 11, brand, fmt.Sprintf("%02d", num), true)
}
func wrapNotes(lines []string) []string {
	out := []string{}
	for _, s := range lines {
		var b strings.Builder
		units := 0
		flush := func() {
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
			units = 0
		}
		for _, c := range s {
			if c == '\n' || c == '\r' {
				flush()
				continue
			}
			n := 2
			if c < 128 {
				n = 1
			}
			if units+n > 96 {
				flush()
			}
			b.WriteRune(c)
			units += n
		}
		flush()
	}
	return out
}
func metricPage(p *slide, v *core.Result, m core.Metric, offset int) {
	p.text(44, 105, 420, 29, 16, muted, metricHeading(m)+" · 合计", true)
	p.text(44, 133, 690, 45, 30, brand, wordNumber(v.Total, m), true)
	if v.Plan.Group == "" || len(v.Rows) == 0 {
		return
	}
	upper := min(offset+7, len(v.Rows))
	p.text(698, 130, 218, 35, 12, muted, fmt.Sprintf("分组 %d–%d    /    共 %d", offset+1, upper, len(v.Rows)), false)
	low, high := 0.0, 0.0
	for _, row := range v.Rows {
		if n, ok := row[m.Key].(float64); ok && !math.IsNaN(n) && !math.IsInf(n, 0) {
			low = min(low, n)
			high = max(high, n)
		}
	}
	scale := max(math.Abs(low), high)
	if scale == 0 {
		scale = 1
	}
	extent := high/scale - low/scale
	if extent == 0 {
		extent = 1
	}
	unit := 467 / extent
	zero := 256 - int(math.Round(low/scale*unit))
	for j, row := range v.Rows[offset:upper] {
		y := 189 + j*41
		p.text(44, y, 200, 34, 13, ink, groupLabel(row, v.Plan.Group), false)
		p.rect(256, y+12, 467, 10, "EFF1FA")
		if _, ok := numeric(row[m.Key]); ok {
			n := row[m.Key].(float64)
			bar := int(math.Round(n / scale * unit))
			if bar < 0 {
				p.rect(zero+bar, y+12, -bar, 10, "D55952")
			} else {
				p.rect(zero, y+12, bar, 10, brand)
			}
		}
		p.rect(zero, y+9, 1, 16, "A9B4CB")
		p.text(745, y, 170, 34, 14, ink, wordNumber(row, m), true)
	}
}
func briefGridSlide(s Section, number int) *slide {
	rows := 0
	grid := false
	for _, block := range s.Brief {
		if block.compactGrid() {
			rows += len(block.Rows)
			grid = true
		} else {
			rows += len(wrapNotes(block.lines()))
		}
	}
	if !grid || rows > 10 {
		return nil
	}
	p := &slide{}
	p.page(s.Title, s.Context, number)
	y := 106
	for _, block := range s.Brief {
		if !block.compactGrid() {
			for _, line := range wrapNotes(block.lines()) {
				p.text(44, y, 870, 34, 15, ink, line, false)
				y += 36
			}
			continue
		}
		for i, row := range block.Rows {
			bg, fg := "F5F6FF", ink
			if i == 0 {
				bg, fg = brand, "FFFFFF"
			} else if i%2 == 1 {
				bg = "E9ECFC"
			}
			p.rect(44, y, 870, 35, bg)
			for j, cell := range row {
				p.text(54+j*870/len(row), y, 870/len(row)-18, 35, 14, fg, plainBrief(cell), i == 0)
			}
			y += 36
		}
	}
	return p
}

func (r Report) slides() ([]byte, error) {
	cover := &slide{}
	cover.rect(0, 0, 960, 540, "F5F6FF")
	cover.rect(44, 54, 48, 6, brand)
	cover.text(44, 74, 660, 40, 16, brand, "知衡     /     业务报告", true)
	size := 36
	if len([]rune(r.Title)) > 36 {
		size = 28
	}
	cover.text(44, 152, 595, 182, size, ink, r.Title, true)
	cover.text(44, 355, 604, 82, 15, muted, r.Context, false)
	for i, h := range []int{115, 198, 277, 348} {
		cover.rect(688+55*i, 440-h, 37, h, []string{"C4CDF8", "9EA9F6", "7E88EB", brand}[i])
	}
	pages := []*slide{cover}
	for _, s := range r.Sections {
		if p := briefGridSlide(s, len(pages)+1); p != nil {
			if len(pages) >= 100 {
				return nil, core.Bad("演示文稿超过 100 页，请精简后导出")
			}
			pages = append(pages, p)
			continue
		}
		note := s.facts()
		if v := s.Result; v != nil {
			subtitle := v.Plan.From + " 至 " + v.Plan.To + " · " + v.Scope + " · " + v.SourceName + fmt.Sprintf(" v%d", v.Version)
			for _, m := range v.Metrics {
				for i := 0; i < max(1, len(v.Rows)); i += 7 {
					if len(pages) >= 100 {
						return nil, core.Bad("演示文稿超过 100 页，请减少明细或使用 Excel")
					}
					p := &slide{}
					p.page(s.Title, subtitle, len(pages)+1)
					metricPage(p, v, m, i)
					pages = append(pages, p)
					if v.Plan.Group == "" {
						break
					}
				}
			}
		}
		if s.Brief == nil && len(note) > 0 && note[0] == s.Context {
			note = note[1:]
		}
		if s.Brief == nil && s.Question == "" && len(note) > 0 {
			note = note[1:]
		}
		lines := wrapNotes(note)
		for i := 0; i < len(lines); i += 11 {
			if len(pages) >= 100 {
				return nil, core.Bad("内容较长，请精简后导出或使用 Word")
			}
			p := &slide{}
			p.page(s.Title, s.Context, len(pages)+1)
			for k, text := range lines[i:min(i+11, len(lines))] {
				color := ink
				if i+k == 0 {
					color = brand
				}
				p.text(44, 111+33*k, 870, 31, 15, color, text, i+k == 0)
			}
			pages = append(pages, p)
		}
	}
	return packSlides(pages)
}
