package server

import (
	"testing"
	"zhiheng/internal/config"
)

func TestSkillSafety(t *testing.T) {
	s, e := parsePackage("---\nname: office_writer\ndescription: 简报\n---\n总结重点\n")
	if e != nil || s.Active || s.Kind != "chat" || s.Prompt != "总结重点" || s.Template != "{{question}}" {
		t.Fatal(s, e)
	}
	for _, p := range []string{"actions: [text]", "command: local", "title: abc\nname: duplicate", "kind: tool", "kind: data\ntemplate: '{{account}}'", "kind: knowledge", "allowed-tools: shell"} {
		if _, e := parsePackage("---\nname: fail\n" + p + "\n---\nrun"); e == nil {
			t.Error("accepted", p)
		}
	}
}
func TestModelAllowlist(t *testing.T) {
	var a App
	a.Cfg.Services.Models = map[string]config.ModelService{
		"alpha": {Name: "alpha", KnowledgeAnswers: true, FailoverTo: []string{"beta"}},
		"beta":  {Name: "beta"},
		"gamma": {Name: "gamma"},
	}
	for _, targets := range [][]string{{"beta", "beta"}, {"gamma"}, {"alpha"}, {"unknown"}} {
		if _, err := a.servicesFor(modelProfile{Provider: "alpha", Fallbacks: targets}); err == nil {
			t.Fatal(targets)
		}
	}
	chain, e := a.servicesFor(modelProfile{Provider: "alpha", Fallbacks: []string{"beta"}})
	if e != nil || len(chain) != 2 || extractAllowed(chain) {
		t.Fatal(chain, e)
	}
}
