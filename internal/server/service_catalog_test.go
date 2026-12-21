package server

import (
	"strings"
	"testing"
	"zhiheng/internal/config"
)

func TestRuntimeServiceSnapshot(t *testing.T) {
	def := config.MCPDefinition{Input: "input", Login: "actor", Department: "dept", ReadOnly: true}
	base := config.Services{
		Staged:     []string{"model/team", "extension/dev"},
		Models:     map[string]config.ModelService{"team": {Endpoint: "https://office/api", Name: "m", Key: "test", AllowedModels: []string{"beta"}, Concurrency: 5}},
		MCP:        map[string]config.MCPService{"sales": {Endpoint: "https://office", Tools: map[string]config.MCPDefinition{"read": def, "extra": def}}},
		Extensions: map[string]config.Extension{"dev": {Protocol: "acp", Socket: "dev", Digest: strings.Repeat("1", 64), Version: "1", Name: "demo", ReadFiles: true}},
	}
	initial, e := buildSnapshot(base, 1, nil)
	if e != nil || len(initial.services.Models) != 0 || len(initial.services.MCP) != 1 || len(initial.invalid) > 0 {
		t.Fatal("inactive candidates mounted", e)
	}
	choice := initial.selected["model/team"].Choice
	choice.Model = "beta"
	choice.Active = true
	tool := initial.selected["mcp/sales"].Choice
	tool.Tools = []string{"read"}
	set := map[string]serviceSetting{choice.id(): {choice, serviceStamp(base, choice)}, tool.id(): {tool, serviceStamp(base, tool)}}
	second, e := buildSnapshot(base, 2, set)
	if e != nil || second.services.Models["team"].Name != "beta" || len(second.services.MCP["sales"].Tools) != 1 || len(initial.services.MCP["sales"].Tools) != 2 || len(base.MCP["sales"].Tools) != 2 {
		t.Fatal("configuration leaked", e)
	}
	m := base.Models["team"]
	m.Key = "rotated"
	base.Models["team"] = m
	third, _ := buildSnapshot(base, 3, set)
	if third.services.Models["team"].Key != m.Key {
		t.Fatal("rotation")
	}
	m.Endpoint = "https://elsewhere/"
	base.Models["team"] = m
	stale, _ := buildSnapshot(base, 4, set)
	if !stale.invalid["model/team"] || len(stale.services.Models) > 0 {
		t.Fatal("destination change must be reapproved")
	}
	x := initial.selected["extension/dev"].Choice
	x.Trust = "copy"
	if _, _, _, e := effectiveChoice(base, x); e == nil {
		t.Fatal("excess trust")
	}
	choice.Concurrency = 0
	if _, _, _, e := effectiveChoice(base, choice); e == nil {
		t.Fatal("removed operator cap")
	}
	tool.Tools = []string{"read", "unknown"}
	if _, _, _, e := effectiveChoice(base, tool); e == nil {
		t.Fatal("tool not authorized")
	}
}
