package localindex

import (
	"strings"
	"testing"
)

func TestHybrid(t *testing.T) {
	q := Parse("出差报账", [][]string{{"出差报账", "差旅报销"}})
	text := "制度 FIN-902 规定差旅报销须在次月提交。"
	score, kind := q.Score("", text, Embed(text), 0)
	if score < 1 || kind != "synonym" || q.TSQuery() == "" {
		t.Fatal(score, kind)
	}
	if x, _ := Parse("FIN-908", nil).Score("", text, Embed(text), 0); x != 0 {
		t.Fatal("wrong identifier")
	}
	if x, k := Parse("FIN-902", nil).Score("", text, Embed(text), 0); x <= score || k != "exact" {
		t.Fatal("identifier")
	}
	if x, k := Parse("差旅报销规定", nil).Score("", text, Embed(text), .1); x <= 0 || k != "vector" {
		t.Fatal("sparse fusion")
	}
}
func TestOffsets(t *testing.T) {
	parts := Split([]string{"first", strings.Repeat("文", 1500) + "\n第三段"})
	if len(parts) != 3 || parts[2].Page != 2 || !strings.Contains(parts[2].Body, "第三段") {
		t.Fatal(len(parts))
	}
}
