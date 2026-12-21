package config

import "testing"

func TestStaticToolMapping(t *testing.T) {
	def := MCPDefinition{Input: "query", Login: "actor", Department: "dept", ReadOnly: true}
	service := MCPService{Endpoint: "https://internal/mcp", Tools: map[string]MCPDefinition{"ticket": def}}
	validate := func(v MCPService) error { return (Services{MCP: map[string]MCPService{"office": v}}).validateTools() }
	if e := validate(service); e != nil {
		t.Fatal(e)
	}
	for _, endpoint := range []string{"http://internal/mcp", "https://internal/mcp?code=x", "https://x:y@host/", "file:///mnt/"} {
		other := service
		other.Endpoint = endpoint
		if validate(other) == nil {
			t.Fatal("unexpected endpoint", endpoint)
		}
	}
	def.Login = def.Input
	service.Tools["ticket"] = def
	if validate(service) == nil {
		t.Fatal("duplicate mapping")
	}
	def.Login = "actor"
	def.ReadOnly = false
	service.Tools["ticket"] = def
	if validate(service) == nil {
		t.Fatal("mutable tools must not be allowed")
	}
}
