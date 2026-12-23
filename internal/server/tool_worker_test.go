package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func workerRequest(t *testing.T, w *toolWorker, op, nonce, body string, authorized bool) (int, string) {
	t.Helper()
	out := httptest.NewRecorder()
	g := gin.New()
	g.POST("/api/tool-worker/:op", w.handle)
	req := httptest.NewRequest("POST", "/api/tool-worker/"+op, bytes.NewBufferString(body))
	if nonce == "" {
		nonce = fmt.Sprintf("%d.%s", time.Now().Unix(), config.Random(16))
	}
	req.Header.Set("X-Worker-Nonce", nonce)
	if authorized {
		req.Header.Set("X-Worker-Mac", w.sign(op, nonce, []byte(body)))
	}
	g.ServeHTTP(out, req)
	if out.Code == 200 && out.Header().Get("X-Worker-Mac") != w.sign("reply/"+op, nonce, out.Body.Bytes()) {
		t.Fatal("unsigned worker response")
	}
	return out.Code, out.Body.String()
}
func TestActionWorkerPairing(t *testing.T) {
	w := newToolWorker(config.ToolWorker{Key: config.Random(32)})
	if status, _ := workerRequest(t, w, "claim", "", "{}", false); status != 403 {
		t.Fatal("unpaired claim")
	}
	nonce := fmt.Sprintf("%d.%s", time.Now().Unix(), config.Random(16))
	if status, _ := workerRequest(t, w, "active", nonce, `{"id":"test"}`, true); status != 200 {
		t.Fatal(status)
	}
	if status, _ := workerRequest(t, w, "active", nonce, `{"id":"test"}`, true); status != 403 {
		t.Fatal("replayed request")
	}
	expired := fmt.Sprintf("%d.%s", time.Now().Unix()-65, config.Random(16))
	if status, _ := workerRequest(t, w, "active", expired, `{"id":"test"}`, true); status != 403 {
		t.Fatal("expired request")
	}
}
func TestActionWorkerOnlySendsApprovedFields(t *testing.T) {
	a := &App{toolWorker: newToolWorker(config.ToolWorker{Key: config.Random(32)})}
	svc := config.MCPService{Extension: &config.Extension{Protocol: "web_search"}}
	u := core.Actor{Login: "hidden", Dept: "private", Active: true, Access: &core.Authorization{Check: func(code string) bool { return code == "ai:tool:web" }}}
	req := agent.ToolRequest{Name: "run", User: u, Input: "internal question", Invocation: "private token", Arguments: map[string]any{"query": "public query"}}
	done := make(chan error, 1)
	go func() {
		result, e := a.invokeTool(t.Context(), svc, req)
		if e == nil && result.Text != "approved output" {
			e = fmt.Errorf("unexpected result %q", result.Text)
		}
		done <- e
	}()
	status, raw := workerRequest(t, a.toolWorker, "claim", "", "{}", true)
	var job actionJob
	if status != 200 || json.Unmarshal([]byte(raw), &job) != nil || job.Kind != "web_search" || job.ID == "" || core.JSON(job.Args) != `{"query":"public query"}` || strings.Contains(raw, "hidden") || strings.Contains(raw, "private") || strings.Contains(raw, "internal") {
		t.Fatal("unsafe worker claim", raw)
	}
	body := core.JSON(obj{"id": job.ID, "data": obj{"text": "approved output"}})
	if _, r := workerRequest(t, a.toolWorker, "result", "", body, true); r != "true" {
		t.Fatal("result rejected")
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if _, r := workerRequest(t, a.toolWorker, "result", "", body, true); r != "false" {
		t.Fatal("duplicate result")
	}
	req.User.Access = &core.Authorization{Check: func(string) bool { return false }}
	if _, e := a.invokeTool(t.Context(), svc, req); e != core.Denied {
		t.Fatal("ungranted action")
	}
}
func TestActionWorkerRevokesCancelledJob(t *testing.T) {
	w := newToolWorker(config.ToolWorker{Key: config.Random(32)})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { var v bool; done <- w.call(ctx, "probe", nil, 3, &v) }()
	job := <-w.jobs
	cancel()
	if e := <-done; e == nil {
		t.Fatal("cancel ignored")
	}
	if _, ok := w.active.Load(job.ID); ok {
		t.Fatal("cancelled job still active")
	}
}
func TestActionReviewBoundToProviderAndSession(t *testing.T) {
	id := int64(1)
	original := AgentRun{Kind: "tool", ToolName: "test/run", ThreadID: &id, ToolArguments: `{"language":"sh","code":"pwd"}`}
	s := config.Services{ToolWorker: config.ToolWorker{Key: config.Random(32)}, Extensions: map[string]config.Extension{"test": {Name: "脚本", Version: "1", Protocol: "sandbox"}}}
	if e := s.MountApproved(); e != nil {
		t.Fatal(e)
	}
	a := &App{Cfg: config.Config{Services: s}}
	c := workerConfig{MCP: s.MCP["test"], Skill: skill{Kind: "tool"}, Tool: toolBinding{Service: "test", Remote: "run"}}
	if a.reusable(original) || !a.knownTool(c.Tool) {
		t.Fatal("unexpected approval state")
	}
	if _, e := decodeArguments(original, c); e != nil {
		t.Fatal(e)
	}
	d := original
	d.BoardID = &id
	for _, code := range []string{"ai:team:run", "ai:goal:run", "ai:plan:run"} {
		d.Delegation = code
		if _, e := decodeArguments(d, c); e != nil {
			t.Fatal(e)
		}
	}
	for _, change := range []func(*AgentRun){
		func(x *AgentRun) { x.TokenID = &id },
		func(x *AgentRun) { x.EmbedID = &id },
		func(x *AgentRun) { x.Delegation = "ai:channel:run" },
		func(x *AgentRun) { x.FlowRunID = &id },
	} {
		x := original
		change(&x)
		if _, e := decodeArguments(x, c); e == nil {
			t.Fatal("unexpected delegated access")
		}
	}
	c.Services = []modelTarget{{}}
	prev := c.providerStamp()
	c.MCP.Extension.Version = "2"
	if c.providerStamp() == prev {
		t.Fatal("unchanged contract after operator update")
	}
}
