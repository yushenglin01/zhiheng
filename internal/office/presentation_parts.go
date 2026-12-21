package office

import (
	"fmt"
	"strings"
)

func rels(path string, links ...[2]string) part {
	var s strings.Builder
	s.WriteString(`<Relationships xmlns="` + packageNS + `">`)
	for i, x := range links {
		fmt.Fprintf(&s, `<Relationship Id="rId%d" Type="%s/%s" Target="%s"/>`, i+1, relNS, x[0], x[1])
	}
	return part{path, "", s.String() + "</Relationships>"}
}
func deckTheme() string {
	var colors strings.Builder
	for _, p := range [][2]string{{"dk1", ink}, {"lt1", "FFFFFF"}, {"dk2", muted}, {"lt2", "F5F6FF"}, {"accent1", brand}, {"accent2", "12948A"}, {"accent3", "EC8557"}, {"accent4", "4269D9"}, {"accent5", "8B5EDB"}, {"accent6", "C43350"}, {"hlink", "3030CA"}, {"folHlink", "7B3D94"}} {
		fmt.Fprintf(&colors, `<a:%s><a:srgbClr val="%s"/></a:%s>`, p[0], p[1], p[0])
	}
	font := `<a:latin typeface="Aptos"/><a:ea typeface="Microsoft YaHei"/><a:cs typeface="Arial"/>`
	fill := `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	line := `<a:ln w="12700">` + fill + `<a:prstDash val="solid"/></a:ln>`
	return `<a:theme xmlns:a="` + drawingNS + `" name="知衡"><a:themeElements><a:clrScheme name="靛蓝">` + colors.String() +
		`</a:clrScheme><a:fontScheme name="知衡"><a:majorFont>` + font + `</a:majorFont><a:minorFont>` + font + `</a:minorFont></a:fontScheme><a:fmtScheme name="基础"><a:fillStyleLst>` + strings.Repeat(fill, 3) +
		`</a:fillStyleLst><a:lnStyleLst>` + strings.Repeat(line, 3) + `</a:lnStyleLst><a:effectStyleLst>` + strings.Repeat("<a:effectStyle><a:effectLst/></a:effectStyle>", 3) +
		`</a:effectStyleLst><a:bgFillStyleLst>` + strings.Repeat(fill, 3) + `</a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`
}
func packSlides(pages []*slide) ([]byte, error) {
	tree := treeOpen + "</p:spTree></p:cSld>"
	clr := `<p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>`
	master := `<p:sldMaster` + pptNS + `><p:cSld><p:bg><p:bgPr>` + solid("FFFFFF") + `<a:effectLst/></p:bgPr></p:bg>` + tree +
		`<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst><p:txStyles><p:titleStyle/><p:bodyStyle/><p:otherStyle/></p:txStyles></p:sldMaster>`
	parts := []part{
		{"ppt/presentation.xml", PowerPointType + ".main+xml", ""},
		{"ppt/slideMasters/slideMaster1.xml", pptType + "slideMaster+xml", master},
		rels("ppt/slideMasters/_rels/slideMaster1.xml.rels", [2]string{"slideLayout", "../slideLayouts/slideLayout1.xml"}, [2]string{"theme", "../theme/theme1.xml"}),
		{"ppt/slideLayouts/slideLayout1.xml", pptType + "slideLayout+xml", `<p:sldLayout` + pptNS + ` type="blank" preserve="1"><p:cSld name="空白">` + tree + clr + "</p:sldLayout>"},
		rels("ppt/slideLayouts/_rels/slideLayout1.xml.rels", [2]string{"slideMaster", "../slideMasters/slideMaster1.xml"}),
		{"ppt/theme/theme1.xml", "application/vnd.openxmlformats-officedocument.theme+xml", deckTheme()},
	}
	links := [][2]string{{"slideMaster", "slideMasters/slideMaster1.xml"}}
	var ids strings.Builder
	for i, p := range pages {
		name := fmt.Sprintf("slide%d.xml", i+1)
		links = append(links, [2]string{"slide", "slides/" + name})
		fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="rId%d"/>`, i+256, i+2)
		body := `<p:sld` + pptNS + `><p:cSld>` + treeOpen + p.xml.String() + "</p:spTree></p:cSld>" + clr + "</p:sld>"
		parts = append(parts, part{"ppt/slides/" + name, pptType + "slide+xml", body}, rels("ppt/slides/_rels/"+name+".rels", [2]string{"slideLayout", "../slideLayouts/slideLayout1.xml"}))
	}
	parts[0].content = `<p:presentation` + pptNS + `><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst><p:sldIdLst>` + ids.String() + `</p:sldIdLst><p:sldSz cx="12192000" cy="6858000" type="screen16x9"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`
	return pack(append(parts, rels("ppt/_rels/presentation.xml.rels", links...)))
}
