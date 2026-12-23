package config

import (
	"strings"
	"testing"
)

func TestActionsRequireOperatorAndStayInControlSpace(t *testing.T) {
	ext := Extension{Name: "浏览器", Protocol: "browser", Version: "1.0", Hosts: []string{"docs.python.org"}}
	s := Services{Extensions: map[string]Extension{"browser": ext}}
	if s.MountApproved() == nil {
		t.Fatal("registered without a paired worker")
	}
	s.ToolWorker = ToolWorker{Key: Random(32), Market: true}
	if e := s.MountApproved(); e != nil {
		t.Fatal(e)
	}
	definition := s.MCP["browser"].Tools["run"]
	if definition.ReadOnly || definition.Reusable || !definition.Params["url"].Required {
		t.Fatal("unexpected action contract")
	}
	if (&Services{MCP: s.MCP}).validateTools() == nil {
		t.Fatal("an action became an ordinary MCP service")
	}
	s.Spaces = map[string]SpacePolicy{"1": {Extensions: []string{"browser"}}}
	if s.checkSpaces() == nil {
		t.Fatal("worker delegated to space")
	}
	child := s.ForSpace(1)
	if len(child.Extensions) != 0 || len(child.MCP) != 0 || child.ToolWorker != (ToolWorker{}) {
		t.Fatal("worker crossed space boundary")
	}
	for _, h := range []string{"127.0.0.1", "host.internal", "http://public.net", "*.public.net", "user@public.net", "public.net:443", "public..net", "localhost"} {
		ext.Hosts = []string{h}
		if ext.valid() {
			t.Errorf("accepted host %q", h)
		}
	}
	ext.Hosts = []string{"example.org"}
	ext.Module = "exec"
	if ext.valid() {
		t.Fatal("action declared module")
	}
	ext.Module = ""
	ext.ReadFiles = true
	if ext.valid() {
		t.Fatal("action accepted host files")
	}
}
func TestActionParameters(t *testing.T) {
	ext := Extension{Protocol: "browser", Hosts: []string{"playwright.dev"}}
	const url = "https://playwright.dev/docs/intro"
	valid := map[string]any{"url": url, "steps": []any{map[string]any{"action": "read", "selector": "h1"}, map[string]any{"action": "fill", "selector": "input", "value": "ok"}, map[string]any{"action": "press", "selector": "input", "value": "Enter"}}}
	if err := ext.ValidateAction(valid); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "http://playwright.dev", "https://playwright.dev:8080", "https://user@playwright.dev", "https://127.0.0.1", "https://playwright.dev.other.com", "https://playwright.dev\\@other.com", "//playwright.dev", "file:///Users/private", "https://[::1]"} {
		if ext.ValidateAction(map[string]any{"url": raw}) == nil {
			t.Errorf("unapproved URL %q", raw)
		}
	}
	for _, op := range []any{nil, map[string]any{"action": "eval", "selector": "h1"}, map[string]any{"action": "click", "selector": "h1", "value": "unexpected"}, map[string]any{"action": "press", "selector": "h1", "value": "Control+V"}, map[string]any{"action": "fill", "selector": "h1"}, map[string]any{"action": "click", "selector": "#a >> text=b"}, map[string]any{"action": "click", "selector": "body", "extra": 1}} {
		if ext.ValidateAction(map[string]any{"url": url, "steps": []any{op}}) == nil {
			t.Errorf("accepted step %#v", op)
		}
	}
	ext.Protocol = "sandbox"
	if e := ext.ValidateAction(map[string]any{"code": "print(input())\n", "language": "python", "stdin": "\n"}); e != nil {
		t.Fatal(e)
	}
	for _, args := range []map[string]any{nil, {"code": "date", "language": "host"}, {"code": "ok", "language": "sh", "args": []any{}}, {"code": "\x00", "language": "python"}, {"code": strings.Repeat("x", 2001), "language": "sh"}} {
		if ext.ValidateAction(args) == nil {
			t.Errorf("accepted script argument %#v", args)
		}
	}
	ext.Protocol = "web_search"
	if e := ext.ValidateAction(map[string]any{"query": "公开文档", "limit": float64(6)}); e != nil {
		t.Fatal(e)
	}
	for _, args := range []map[string]any{nil, {"query": "one\ntwo"}, {"query": "public", "actor": "a"}, {"query": "public", "limit": 7.0}, {"query": "public", "limit": 1.5}} {
		if ext.ValidateAction(args) == nil {
			t.Errorf("accepted search argument %#v", args)
		}
	}
}
