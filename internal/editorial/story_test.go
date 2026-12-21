package editorial

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func sample() Story {
	return Story{Title: "运营手记", Body: "本月先检查订单入账时间，再分析转化率。\n记录口径变化，避免重复计算。", Audience: "department", Theme: "pine", Layout: "article"}
}

func TestCleanAndCheck(t *testing.T) {
	s := sample()
	s.Body = "  " + strings.ReplaceAll(s.Body, "\n", "\r\n \n") + "\n"
	s.Layout = "cards"
	s.Images = []Illustration{{ID: 11, After: 2, Alt: "口径说明"}}
	if e := s.Clean(); e != nil || strings.Contains(s.Body, "\r") || len(s.Lines()) != 2 || s.Sources == nil || s.Tags == nil {
		t.Fatal(e, s)
	}
	if r := s.Check(nil, nil); len(r.Blocks) > 0 || r.Paragraphs != 2 || len(r.Warnings) != 1 {
		t.Fatal(r)
	}
	for _, change := range []func(*Story){
		func(x *Story) { x.Body = "文\u202e示例" },
		func(x *Story) { x.Title = "---" },
		func(x *Story) { x.Tags = []string{"KPI", "Ｋ ｐＩ"} },
		func(x *Story) { x.Body = strings.Repeat("词\n", 161) },
		func(x *Story) { x.Images = []Illustration{{ID: 1, Alt: "图"}, {ID: 2, Alt: "图"}} },
		func(x *Story) { x.Sources = []Citation{{1, 1}, {1, 2}} },
		func(x *Story) { x.Audience = "anonymous" },
		func(x *Story) { x.Layout = "html" },
		func(x *Story) { x.Theme = "url" },
	} {
		v := sample()
		change(&v)
		if v.Clean() == nil {
			t.Fatalf("unexpectedly accepted %+v", v)
		}
	}
	for _, change := range []func(*Story){
		func(x *Story) { x.Body = strings.Repeat("行", 121) + "\n结论" },
		func(x *Story) { x.Title = strings.Repeat("长", 37) },
		func(x *Story) { x.Body = strings.Repeat("段落文字\n", 9) },
		func(x *Story) { x.Summary = "PＡSSwOrD：example" },
		func(x *Story) { x.Body += "\npostgresql://test" },
		func(x *Story) { x.Images = []Illustration{{ID: 12, After: 3, Alt: "图"}} },
		func(x *Story) { x.Images = []Illustration{{ID: 12, After: 2, Alt: "数 据/保 密"}} },
	} {
		v := s
		change(&v)
		if e := v.Clean(); e != nil {
			t.Fatal(e)
		}
		b := v.Check([]string{"数据保密"}, nil).Blocks
		if len(b) != 1 || strings.Contains(b[0], "数据保密") {
			t.Fatal(b)
		}
	}
}

func TestSuggestAndPrompt(t *testing.T) {
	s := sample()
	s.Body = "值得一提的是，" + s.Body + "\n记录口径变化，避免重复计算！"
	if r := s.Check(nil, nil); r.Fillers != 1 || r.Repeated != 1 {
		t.Fatal(r)
	}
	p := Preferences{Reader: "编辑部", Avoid: []string{"必然"}}
	if !p.Valid() || Words([]string{"华 东", "华东"}, 5, 4) {
		t.Fatal("profile")
	}
	if v, e := s.Suggest("polish", "", p, nil); e != nil || v != sample().Body {
		t.Fatal(e, v)
	}
	if _, e := s.Suggest("compose", "", p, nil); e == nil {
		t.Fatal("no material")
	}
	d := []Material{{Title: "业务日历", Excerpt: Excerpt("  每周二入账。\n下一条规则")}}
	if d[0].Excerpt != "每周二入账。" {
		t.Fatal(d)
	}
	if v, e := s.Suggest("compose", "", p, d); e != nil || !strings.Contains(v, "编辑部") || !strings.Contains(v, "每周二入账。") {
		t.Fatal(e, v)
	}
	if v, e := s.Prompt("compose", "重点分析订单", p, d); e != nil || !strings.Contains(v, "业务日历") {
		t.Fatal(e)
	}
	for _, notes := range []string{"密码：abc123", "Bearer synthetic123", "ＰＡＳＳＷＯＲＤ＝demo", "x\u0000", strings.Repeat("a", 1501)} {
		if _, e := s.Prompt("compose", notes, p, d); e == nil {
			t.Error("invalid notes")
		}
	}
}

func TestRaster(t *testing.T) {
	var buf bytes.Buffer
	if e := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 18, 12))); e != nil {
		t.Fatal(e)
	}
	buf.WriteString("trailing-metadata")
	b, w, h, e := Raster(buf.Bytes())
	if e != nil || w != 18 || h != 12 || bytes.Contains(b, []byte("trailing-metadata")) {
		t.Fatal(w, h, e)
	}
	im, e := jpeg.Decode(bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	if r, g, b, _ := im.At(0, 0).RGBA(); r < 65000 || g < 65000 || b < 65000 {
		t.Fatal("transparent background not flattened")
	}
	if _, _, _, e = Raster(b); e != nil {
		t.Fatal(e)
	}
	buf.Reset()
	if e = png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4097, 1))); e != nil {
		t.Fatal(e)
	}
	for _, v := range [][]byte{nil, buf.Bytes(), []byte("<svg/>"), b[:32], make([]byte, (3<<20)+1)} {
		if _, _, _, e = Raster(v); e == nil {
			t.Error("invalid or oversized image")
		}
	}
}
