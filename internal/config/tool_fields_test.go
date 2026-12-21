package config

import "testing"

func TestNestedFields(t *testing.T) {
	def := MCPDefinition{Input: "query", Login: "actor", Department: "dept", Params: map[string]ToolParam{
		"criteria": {Type: "array", Required: true, Items: &ToolParam{Type: "object", Properties: map[string]ToolParam{"group": {Type: "string", Required: true, Enum: []string{"甲", "乙"}}, "active": {Type: "boolean"}}}},
	}}
	if !def.validParams() || def.ValidateArguments(map[string]any{"criteria": []any{map[string]any{"group": "甲", "active": false}}}) != nil {
		t.Fatal("valid arguments rejected")
	}
	for _, x := range []any{false, nil, []any{map[string]any{"group": "丙"}}, []any{map[string]any{"group": "甲", "actor": "other"}}, []any{map[string]any{"active": true}}} {
		if def.ValidateArguments(map[string]any{"criteria": x}) == nil {
			t.Fatal("invalid args accepted", x)
		}
	}
	for _, k := range []string{"query", "actor", "dept", "constructor", "prototype"} {
		def.Params[k] = ToolParam{Type: "number"}
		if def.validParams() {
			t.Fatal(k)
		}
		delete(def.Params, k)
	}
}
