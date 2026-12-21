package server

import (
	"testing"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
)

func TestEmployeeKnowledgeDoesNotInheritSupervisorKey(t *testing.T) {
	const search = "knowledge:document:search"
	member := core.Grant{Code: "staff", Scope: "department", Clearance: "member", Codes: []string{"knowledge:document:view", search, "ai:agent:view", "ai:agent:run"}}
	u := core.Actor{Active: true, Role: "manager", Dept: "华东运营", Action: search}
	var err error
	u.Access, err = access.Compile([]core.Grant{access.Builtin("manager"), member}, core.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := knowledgeIdentity(u); !ok {
		t.Fatal("supervisor should be able to search directly")
	}
	who, err := agentIdentity(u, 12, "knowledge")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := knowledgeIdentity(who); ok {
		t.Fatal("unrelated supervisor credential used by employee")
	}
	who.Role = "member"
	if _, ok := knowledgeIdentity(who); !ok {
		t.Fatal("eligible member search denied")
	}
	who.Access.Limits.Documents = []int64{3}
	if _, ok := knowledgeIdentity(who); ok {
		t.Fatal("remote key must not override local allowlist")
	}
	who.Access.Limits = core.Limits{}
	who.Access.Grants[0].Scope = "self"
	if _, ok := knowledgeIdentity(who); ok {
		t.Fatal("self-only access must never send remote requests")
	}
}
