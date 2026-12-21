package workflow

import (
	"slices"
	"testing"
)

func TestInspectDefinition(t *testing.T) {
	valid := `{"name":"周报","nodes":[{"key":"data","kind":"agent","agentId":1,"skillId":1,"name":"查询","question":"昨日消耗"}]}`
	if s, list := Inspect(valid); len(list) != 0 || len(s.Nodes) != 1 {
		t.Fatal(list)
	}
	_, list := Inspect(`{"nodes":[{"kind":"agent","key":"a","needs":["b"]},{"kind":"delay","key":"a","delay":5000}]}`)
	fields := []string{}
	for _, x := range list {
		fields = append(fields, x.Path)
	}
	for _, p := range []string{"$.name", "$.nodes[0].agentId", "$.nodes[0].question", "$.nodes[0].needs[0]", "$.nodes[1].key", "$.nodes[1].delay"} {
		if !slices.Contains(fields, p) {
			t.Fatal(fields)
		}
	}
	for _, raw := range []string{valid + valid, `{"nodes":"bad"}`, `{"name":"xx","name":"xx"}`, `{"other":true}`, "{\n", `{"nodes":[null]}`} {
		if _, x := Inspect(raw); len(x) == 0 {
			t.Fatal(raw)
		}
	}
}
