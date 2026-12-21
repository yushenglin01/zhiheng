package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifiableQuotes(t *testing.T) {
	focus := Focus("请问投放 ROI 怎么计算？")
	if focus != "投放 ROI" {
		t.Fatal(focus)
	}
	body := strings.Repeat("发票核对。", 600) + "投放 ROI 等于收入除以消耗。"
	hits := []Hit{{Title: "口径", Content: Passage(body, focus)}}
	if len([]rune(hits[0].Content)) != 1600 {
		t.Fatal("missing excerpt")
	}
	quotes := LocalQuotes(focus, hits)
	if len(quotes) != 1 || quotes[0].Citation != 1 || quotes[0].Text != "投放 ROI 等于收入除以消耗" {
		t.Fatal(quotes)
	}
	good := Quote{Citation: 1, Text: quotes[0].Text}
	for _, q := range []Quote{good, {Citation: 2, Text: good.Text}, {Citation: 1, Text: "无法核实的回答"}, {Citation: 0, Text: "文本"}, {Citation: 1, Text: ""}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := json.Marshal(map[string]any{"quotes": []Quote{q}})
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(data)}}}})
		}))
		got, err := (Remote{URL: s.URL}).Extract(t.Context(), focus, hits)
		s.Close()
		if (q == good) != (err == nil && len(got) == 1) {
			t.Fatalf("wrong evidence check for %+v", q)
		}
	}
}
