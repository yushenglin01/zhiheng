package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func TestPrivateToolContract(t *testing.T) {
	for _, format := range []string{"json", "sse", "legacy"} {
		t.Run(format, func(t *testing.T) {
			type input struct {
				Query      string `json:"query"`
				Actor      string `json:"actor"`
				Department string `json:"department"`
			}
			var calls atomic.Int32
			const token = "fixture-private-token"
			server := mcp.NewServer(&mcp.Implementation{Name: "local-test", Version: "1.0"}, nil)
			handler := func(_ context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, any, error) {
				calls.Add(1)
				if in.Actor != "chen" || in.Department != "华东运营" {
					return nil, nil, errors.New("unexpected identity")
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: in.Query}}}, nil, nil
			}
			mcp.AddTool(server, &mcp.Tool{Name: "status", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}}, handler)
			mcp.AddTool(server, &mcp.Tool{Name: "change", Annotations: &mcp.ToolAnnotations{}}, handler)
			mcp.AddTool(server, &mcp.Tool{Name: "external", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(true)}}, handler)
			var h http.Handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: format == "json"})
			if format == "legacy" {
				h = mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return server }, nil)
			}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer "+token {
					w.WriteHeader(403)
					return
				}
				h.ServeHTTP(w, r)
			}))
			defer srv.Close()
			def := config.MCPDefinition{Input: "query", Login: "actor", Department: "department", ReadOnly: true}
			p := PrivateTools{client: srv.Client(), Service: config.MCPService{Endpoint: srv.URL + "/mcp", Key: token, Tools: map[string]config.MCPDefinition{"status": def, "change": def, "external": def, "missing": def}}}
			if format == "legacy" {
				p.Service.Transport = "sse"
			}
			req := ToolRequest{Name: "status", CheckOnly: true, User: core.Actor{Login: "chen", Name: "陈", Dept: "华东运营", Role: "member", Active: true}}
			if _, err := p.Invoke(t.Context(), req); err != nil || calls.Load() != 0 {
				t.Fatal("probe must only discover tools", err)
			}
			req.CheckOnly = false
			req.Input = "进度"
			result, err := p.Invoke(t.Context(), req)
			if err != nil || result.Text != req.Input || calls.Load() != 1 {
				t.Fatal("call", result, err, calls.Load())
			}
			for _, name := range []string{"unapproved", "change", "external", "missing"} {
				req.Name = name
				if _, e := p.Invoke(t.Context(), req); e == nil || calls.Load() != 1 {
					t.Fatal("unexpected invocation", name, e)
				}
			}
			req.Name = "status"
			req.Input = token
			result, err = p.Invoke(t.Context(), req)
			if err == nil || result.Text != "" || strings.Contains(err.Error(), token) || calls.Load() != 2 {
				t.Fatal("unredacted output")
			}
			def.Input = "missing"
			p.Service.Tools["status"] = def
			if _, e := p.Invoke(t.Context(), req); e == nil || calls.Load() != 2 {
				t.Fatal("unexpected mapping accepted")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := p.Invoke(ctx, req); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}
