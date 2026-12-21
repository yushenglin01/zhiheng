package wiki

import (
	"strings"
	"testing"
	"zhiheng/internal/store"
)

func TestStudio(t *testing.T) {
	docs := []store.Document{{ID: 1, Revision: 1, Title: "项目", Body: "[[ZH]] 负责 [[审批]]。知衡使用项目代码 P15。"}, {ID: 2, Revision: 2, Title: "预算", Body: "知衡本月上限 5 万元。"}}
	r := Recipe{Entities: []Dictionary{{Kind: "平台", Name: "知衡", Aliases: []string{"ZH"}}}, Templates: []Template{{Name: "上限", Prompt: "项目代码", Category: "risk", Scope: "collection"}}}
	if e := r.Validate([]string{"risk"}); e != nil {
		t.Fatal(e)
	}
	a, e := Compile(docs, "预算", r.Entities, nil)
	if e != nil || len(a.Chunks) != 2 || a.Chunks[0].Entities[0].Name != "知衡" || len(a.Chunks[0].Entities[0].Mentions) != 2 {
		t.Fatal(e, a.Chunks)
	}
	if _, ok := a.Graph.Find("term/zh"); ok {
		t.Fatal("alias node")
	}
	if edges, e := a.Neighbors("term/知衡", 2); e != nil || len(edges) < 3 {
		t.Fatal(e, edges)
	}
	hits := a.Search("P15", 10, true)
	if len(hits) != 2 || hits[0].DocumentID != 1 {
		t.Fatal(hits)
	}
	draft := Extractive(hits, r.Templates[0])
	if !draft.Valid(hits, r.Templates) {
		t.Fatal(draft)
	}
	draft.Evidence[0].Quote = "不存在的事实"
	if draft.Valid(hits, r.Templates) {
		t.Fatal("bad citation")
	}
	docs[1].Body = "改版"
	b, _ := Compile(docs, "预算", r.Entities, a.Chunks)
	if b.Reused != 1 {
		t.Fatal(b.Reused)
	}
	r.Entities[0].Kind = "系统"
	b, _ = Compile(docs, "预算", r.Entities, a.Chunks)
	if b.Reused != 0 {
		t.Fatal(b.Reused)
	}
	r.Entities = append(r.Entities, Dictionary{"产品", "zh", nil})
	if r.Validate([]string{"risk"}) == nil {
		t.Fatal("duplicate alias")
	}
	if s := Repair("[[旧名]] 与 [[旧名2]] 旧名", map[string]string{"旧名": "新名"}); strings.Join(Links(s), ",") != "新名,旧名2" || s != "[[新名]] 与 [[旧名2]] 旧名" {
		t.Fatal(s)
	}
}
