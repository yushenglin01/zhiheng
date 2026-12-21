package office

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportPDF(t *testing.T) {
	r := Report{Title: "经营报告", Sections: []Section{{Title: "上周明细", Question: "投放消耗", Notes: []string{strings.Repeat("金额 332.50 元\n", 56), "%PDF \\ ( ) <script>"}}}}
	b, err := r.Build("pdf")
	if err != nil || !bytes.Contains(b, []byte("/Count 2")) || bytes.Contains(b, []byte("<script>")) || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		t.Fatal("bad document", err)
	}
	pos := bytes.LastIndex(b, []byte("startxref"))
	var offset int
	if _, e := fmt.Sscanf(string(b[pos:]), "startxref\n%d", &offset); e != nil || string(b[offset:offset+4]) != "xref" {
		t.Fatal("cannot locate xref")
	}
	if path, e := exec.LookPath("pdftotext"); e == nil {
		file := filepath.Join(t.TempDir(), "report.pdf")
		if e := os.WriteFile(file, b, 0600); e != nil {
			t.Fatal(e)
		}
		out, e := exec.Command(path, file, "-").CombinedOutput()
		if e != nil || !bytes.Contains(out, []byte("投放消耗")) || bytes.Count(out, []byte("332.50")) != 56 {
			t.Fatalf("reader mismatch %v %.360s", e, out)
		}
	}
}
func TestLiteralMarkdown(t *testing.T) {
	tables := markdownTables("|地域|金额|\n|---|:---:|\n|北京|=1+2|\n|深圳|0032|")
	if len(tables) != 1 || len(tables[0]) != 3 {
		t.Fatal(tables)
	}
	out := textSheet(tables[0])
	if !strings.Contains(out, "=1+2") || strings.Contains(out, "<f>") || !strings.Contains(out, "0032") {
		t.Fatal("unsafe or incorrect cell")
	}
}
