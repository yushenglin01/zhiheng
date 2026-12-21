package wiki

import (
	"slices"
	"strings"
	"testing"
	"zhiheng/internal/store"
)

func TestCitedGraph(t *testing.T) {
	docs := []store.Document{{ID: 42, Title: "销售", Body: "[[ROI]]依赖[[投放]]。不得漏报。先提交审批。", Revision: 4}, {ID: 41, Title: "成本", Body: "投放口径为 5 元。#投放"}}
	idx := Build(docs, "投放", map[string]string{"overview": "[[失效链接]] [[ROI]] 私有内容 [1]"})
	main, _ := idx.Find("overview")
	if !slices.Contains(main.Broken, "失效链接") || !slices.Contains(main.Links, "term/roi") || strings.Contains(main.Markdown(docs), "私有内容") {
		t.Fatal(main)
	}
	for _, key := range []string{"procedure", "risk", "figures", "glossary", "term/投放"} {
		v, ok := idx.Find(key)
		if !ok || len(v.Evidence) == 0 {
			t.Error(key)
		}
	}
	found := false
	for _, e := range idx.Edges {
		if e.From == "term/roi" && e.To == "term/投放" && e.Citation == 1 && e.Label == "依赖" {
			found = true
		}
	}
	if !found || ValidateNote("来源 [3]", 2) == nil || ValidateNote("来源 [2]", 2) != nil {
		t.Error(idx.Edges)
	}
	if strings.Contains(escape("![](https://outside/)"), "https:") {
		t.Error("unsafe markdown")
	}
}
