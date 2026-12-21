package server

import (
	"testing"
	"zhiheng/sdk/plugin"
)

func TestGuardFilesAndParams(t *testing.T) {
	d := AgentRun{ToolName: "private/edit", AgentID: 3, ToolArguments: `{"files":[{"path":"aa.Secret","content":"123"}],"writable":true}`}
	for _, rule := range []guardRule{{Block: true}, {DenyFiles: true}, {ReadOnly: true}, {DenySuffixes: []string{".secret"}}, {MaxBytes: 2}, {DenyParameters: []string{"writable"}}} {
		rule.Enabled = true
		rule.Name = "artifacts"
		rule.Department = "A"
		rule.AgentID = 3
		rule.Tool = d.ToolName
		p := policyProposal{Rules: []guardRule{rule}}
		if e := p.validate(); e != nil {
			t.Fatal(e)
		}
		policy := guardVersion{Rules: p.Rules}
		if !policy.blocked(d, "A", nil) || policy.blocked(d, "B", nil) {
			t.Fatalf("wrong selection %+v", rule)
		}
		policy.Rules[0].Enabled = false
		if policy.blocked(d, "A", nil) {
			t.Fatal("disabled")
		}
	}
	v := guardVersion{Rules: []guardRule{{Enabled: true, DenySuffixes: []string{".log"}}}}
	if !v.blocked(d, "A", []plugin.File{{Path: "result.log"}}) {
		t.Fatal("unchecked returned files")
	}
}
func TestApprovalMatch(t *testing.T) {
	d := AgentRun{ToolRevision: 2, UserRevision: 3, ProviderVersion: "v1", ToolArguments: "a"}
	for _, f := range []func(*AgentRun){func(x *AgentRun) { x.ToolRevision++ }, func(x *AgentRun) { x.UserID++ }, func(x *AgentRun) { x.UserRevision++ }, func(x *AgentRun) { x.ProviderVersion = "v2" }, func(x *AgentRun) { x.ToolArguments = "b" }, func(x *AgentRun) { x.AgentID++ }} {
		other := d
		f(&other)
		if approvalKey(d) == approvalKey(other) {
			t.Fatal("approval not bound")
		}
	}
}
