package office

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func packageForTest(t *testing.T, doc string, extra ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	write := func(name, data string) {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(data)); e != nil {
			t.Fatal(e)
		}
	}
	write("[Content_Types].xml", `<Types><Override PartName="/word/document.xml" ContentType="`+wordMain+`"/></Types>`)
	write("word/document.xml", doc)
	for _, s := range extra {
		write(s, "ignored")
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestReadDocument(t *testing.T) {
	doc := `<w:document xmlns:w="` + WordNamespace + `"><w:body><w:p><w:r><w:t>核对 &amp; 收款</w:t></w:r><w:del><w:r><w:t>deleted</w:t></w:r></w:del></w:p><w:p><w:r><w:t>正文</w:t></w:r></w:p></w:body></w:document>`
	value, e := ReadDOCX(packageForTest(t, doc, "word/_rels/document.xml.rels"))
	if e != nil || value != "核对 & 收款\n正文" {
		t.Fatal(e, value)
	}
	for i, data := range [][]byte{nil, packageForTest(t, "<w/>"), packageForTest(t, doc, "../a"), packageForTest(t, doc, "word/vbaProject.bin"), packageForTest(t, doc, "word/document.xml"), packageForTest(t, strings.Replace(doc, "正文", strings.Repeat("中", 50001), 1)), packageForTest(t, "<!DOCTYPE a>"+doc)} {
		if _, e := ReadDOCX(data); e == nil {
			t.Errorf("invalid %d", i)
		}
	}
}
