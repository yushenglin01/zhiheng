package office

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestCrewBriefOutputs(t *testing.T) {
	text := "# 复核报告\n\n## 核对结果\n\n|批次|合格率|\n|---|---:|\n|乙|89.473684%|\n\n## 建议\n- 修复 **5 件**\n<svg> & <tag>"
	blocks := BriefBlocks(text)
	if len(blocks) != 6 || blocks[2].Kind != "table" || blocks[2].Rows[1][1] != "89.473684%" || blocks[4].Kind != "bullet" {
		t.Fatal(blocks)
	}
	r := BriefReport("备用", "版本", text)
	if r.Title != "复核报告" || len(r.Sections) != 2 || r.Sections[1].Title != "建议" {
		t.Fatal(r)
	}
	for _, ext := range []string{"docx", "pptx"} {
		data, err := r.Build(ext)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		var s strings.Builder
		for _, f := range z.File {
			if strings.HasSuffix(f.Name, ".xml") {
				reader, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				if _, err = io.Copy(&s, reader); err != nil {
					t.Fatal(err)
				}
				reader.Close()
			}
		}
		got := s.String()
		if !strings.Contains(got, "89.473684%") || !strings.Contains(got, "修复 5 件") || !strings.Contains(got, "&lt;svg&gt;") || strings.Contains(got, "|---") || strings.Contains(got, "**5") || ext == "docx" && !strings.Contains(got, "<w:tbl>") {
			t.Fatal("invalid result", ext)
		}
	}
}

func TestCrewBriefLiteral(t *testing.T) {
	x := BriefBlocks("a | b\n--- | bad\n1 | 2\n\n```md\n# literal\n- unchanged\n```")
	if len(x) != 4 || x[1].Kind != "paragraph" || x[3].Text != "# literal\n- unchanged" {
		t.Fatal(x)
	}
}

func TestCrewPDFMathAndTable(t *testing.T) {
	r := BriefReport("结果", "任务　·　复核", "# 合格率\n\n|样本|合格率|\n|---|---|\n|乙|89.47%|\n- 需⌈76×95%⌉件")
	data, err := r.Build("pdf")
	if err != nil || !bytes.Contains(data, []byte(pdfText("89.47%"))) || !bytes.Contains(data, []byte(pdfText("向上取整(76×95%)"))) || bytes.Contains(data, []byte(pdfText("⌈"))) {
		t.Fatal("incorrect PDF table or ceiling rendering", err)
	}
}

func TestBriefFilenamesAndQuotedText(t *testing.T) {
	blocks := BriefBlocks("文件名为 `report.txt`\n> 核对 **20** 件。\n```\n> `保留`\n```")
	if len(blocks) != 3 || blocks[0].lines()[0] != "文件名为 report.txt" || blocks[1].Kind != "quote" || blocks[1].lines()[0] != "“核对 20 件。”" || blocks[2].lines()[0] != "> `保留`" {
		t.Fatal(blocks)
	}
}
