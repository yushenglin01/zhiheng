package server

import (
	"testing"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
)

func TestFileRouteRequiresSeparateGrant(t *testing.T) {
	var a App
	c := workerConfig{}
	c.Skill.Kind = "chat"
	c.Agent.ID = 9
	u := core.Actor{Active: true}
	var err error
	u.Access, err = access.Compile([]core.Grant{{Code: "staff", Scope: "department", Clearance: "member", Codes: []string{"ai:agent:view", "ai:agent:run", "ai:agent:attach"}}}, core.Limits{})
	if err != nil || !agentAllowed(u, 9, "ai:agent:attach") {
		t.Fatal(err)
	}
	_, e := a.planFileRoute(nil, u, c, runInput{Consent: true, RouteFiles: true, checked: []messageFile{{MIME: "image/png"}}})
	if e != core.Denied {
		t.Fatal("attachment grant alone allowed another service", e)
	}
}
