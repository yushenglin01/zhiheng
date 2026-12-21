package office

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestFilePreviews(t *testing.T) {
	r := Report{Title: "经营简报", Sections: []Section{{Title: "摘要", Question: "投放消耗", Notes: []string{"附件核验"}}}}
	for _, ext := range []string{"docx", "xlsx"} {
		b, e := r.Build(ext)
		if e != nil {
			t.Fatal(e)
		}
		v, e := Inspect("a."+ext, b)
		if e != nil || !strings.Contains(v.Text, "附件核验") {
			t.Fatal(ext, v, e)
		}
	}
	var buf bytes.Buffer
	if e := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); e != nil {
		t.Fatal(e)
	}
	if v, e := Inspect("demo.png", buf.Bytes()); e != nil || v.MIME != "image/png" {
		t.Fatal(v, e)
	}
	if v, e := Inspect("demo.html", []byte("<head>hidden</head><p>可见</p><script>hidden</script>")); e != nil || v.Text != "可见" {
		t.Fatal(v, e)
	}
	for name, b := range map[string][]byte{"../x.txt": []byte("hello"), "a.pdf": []byte("not a PDF"), "large.md": bytes.Repeat([]byte("x"), 16001), "a.jpeg": buf.Bytes(), "a.pptx": buf.Bytes(), "a.wav": []byte("bad"), "a.bin": buf.Bytes()} {
		if _, e := Inspect(name, b); e == nil {
			t.Error("accepted invalid format", name)
		}
	}
}
