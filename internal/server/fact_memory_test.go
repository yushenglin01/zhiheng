package server

import (
	"archive/zip"
	"bytes"
	"testing"
	"time"
	"zhiheng/internal/config"
)

func TestFactBundlesAndStrictGrounding(t *testing.T) {
	row := FactText{"fact", "销售", "区域", "月报", "东区按周报送"}
	safe := factArchive{"writer": {Facts: []FactText{row}, Notes: []archiveNote{}}}
	buf, e := safe.pack()
	if e != nil {
		t.Fatal(e)
	}
	kept, e := unpackFacts(buf)
	if e != nil || len(kept["writer"].Facts) != 1 || kept["writer"].Facts[0] != row {
		t.Fatal(e, kept)
	}
	row.Body = "记住密码 123456"
	unsafe, _ := factArchive{"writer": {Facts: []FactText{row}, Notes: []archiveNote{}}}.pack()
	if _, e = unpackFacts(unsafe); e == nil {
		t.Fatal("sensitive import")
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"manifest.json", "writer/notes.json", "../profile.json", "writer/fact.json", "writer/daily.json"} {
		f, _ := z.Create(name)
		f.Write([]byte("[]"))
	}
	z.Close()
	if _, e = unpackFacts(b.Bytes()); e == nil {
		t.Fatal("extra path")
	}
	input := []AgentRun{{ID: 9, Question: "汇报时喜欢先列金额。"}}
	candidate := factDraft{Index: 1, Layer: "profile", Label: "汇报格式", Quote: "喜欢先列金额"}
	if _, id, ok := candidate.ground(input); !ok || id != 9 {
		t.Fatal("grounding")
	}
	candidate.Quote = "喜欢每日报告"
	if _, _, ok := candidate.ground(input); ok {
		t.Fatal("unknown fact accepted")
	}
	before := time.Date(2026, 12, 31, 23, 0, 0, 0, config.Shanghai)
	if tomorrow(before).In(config.Shanghai).Format("2006-01-02 15:04") != "2027-01-01 07:00" {
		t.Fatal("calendar boundary")
	}
}
