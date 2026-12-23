package agent

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
	"zhiheng/internal/netpolicy"
	"zhiheng/sdk/delegation"
	"zhiheng/sdk/plugin"
)

// Tool names, services and parameter mappings come only from the approved
// registry. Clients and models cannot change transport, arguments or identity.
type ToolRequest struct {
	Invocation string
	Assertion  string
	Delta      func(string) error
	Arguments  map[string]any
	Name       string
	Input      string
	User       core.Actor
	CheckOnly  bool
}
type ToolResult struct {
	Files      []plugin.File
	Text       string
	Structured json.RawMessage
}
type ToolProvider interface {
	Invoke(context.Context, ToolRequest) (ToolResult, error)
}
type PrivateTools struct {
	Service config.MCPService
	client  *http.Client
}
type limitedBody struct {
	io.Reader
	io.Closer
}
type toolTransport struct {
	base          http.RoundTripper
	key, endpoint string
	legacy        bool
	postPath      string
}

func (t toolTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.permits(req) {
		return nil, core.Denied
	}
	r := req.Clone(req.Context())
	if t.key != "" {
		r.Header.Set("Authorization", "Bearer "+t.key)
	}
	resp, e := t.base.RoundTrip(r)
	if e != nil {
		return nil, e
	}
	resp.Body = limitedBody{io.LimitReader(resp.Body, 1<<20), resp.Body}
	return resp, nil
}
func matchesTool(t *mcp.Tool, d config.MCPDefinition) bool {
	if t == nil || t.Annotations == nil || !t.Annotations.ReadOnlyHint || t.Annotations.OpenWorldHint != nil && *t.Annotations.OpenWorldHint {
		return false
	}
	var schema struct {
		Type       string
		Properties map[string]json.RawMessage
		Required   []string
	}
	raw, e := json.Marshal(t.InputSchema)
	if e != nil || json.Unmarshal(raw, &schema) != nil || schema.Type != "object" {
		return false
	}
	for _, k := range []string{d.Input, d.Login, d.Department} {
		if !schemaField(schema.Properties[k], config.ToolParam{Type: "string"}) {
			return false
		}
	}
	for _, k := range schema.Required {
		if k != d.Input && k != d.Login && k != d.Department && !d.Params[k].Required {
			return false
		}
	}
	for k, p := range d.Params {
		if !schemaField(schema.Properties[k], p) {
			return false
		}
	}
	return true
}
func schemaField(raw []byte, p config.ToolParam) bool {
	var v struct {
		Type       string
		Properties map[string]json.RawMessage
		Items      json.RawMessage
		Required   []string
		Enum       []string
	}
	if json.Unmarshal(raw, &v) != nil || v.Type != p.Type {
		return false
	}
	if p.Type == "array" {
		return p.Items != nil && schemaField(v.Items, *p.Items)
	}
	if p.Type == "object" {
		for k, t := range p.Properties {
			if !schemaField(v.Properties[k], t) {
				return false
			}
		}
		for _, k := range v.Required {
			if !p.Properties[k].Required {
				return false
			}
		}
	}
	if len(v.Enum) > 0 {
		if len(p.Enum) == 0 {
			return false
		}
		for _, s := range p.Enum {
			if !slices.Contains(v.Enum, s) {
				return false
			}
		}
	}
	return true
}
func (t toolTransport) permits(r *http.Request) bool {
	if !t.legacy {
		return r.URL.String() == t.endpoint
	}
	if r.Method == http.MethodGet {
		return r.URL.String() == t.endpoint
	}
	if r.Method != http.MethodPost || r.URL.User != nil || r.URL.Fragment != "" || r.URL.RawPath != "" {
		return false
	}
	u, err := url.Parse(t.endpoint)
	if err != nil || u.Scheme != r.URL.Scheme || u.Host != r.URL.Host {
		return false
	}
	path := t.postPath
	if path == "" {
		path = u.Path
	}
	if r.URL.Path != path {
		return false
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil || len(q) != 1 {
		return false
	}
	for key, v := range q {
		if !slices.Contains([]string{"sessionid", "sessionId", "session_id"}, key) || len(v) != 1 || !regexp.MustCompile("^[a-zA-Z0-9_.=-]{1,256}$").MatchString(v[0]) {
			return false
		}
	}
	return true
}
func providerFailure(ctx context.Context) error {
	if ctx.Err() == context.Canceled {
		return context.Canceled
	}
	if ctx.Err() == context.DeadlineExceeded {
		return core.Fail(504, "工具响应超时")
	}
	return core.Fail(502, "内网工具调用失败，请检查服务和授权")
}
func (p PrivateTools) Invoke(ctx context.Context, q ToolRequest) (ToolResult, error) {
	var empty ToolResult
	d, ok := p.Service.Tools[q.Name]
	if !ok || !d.ReadOnly || !q.User.Active || q.User.MustChange || !q.User.Valid() || (!q.CheckOnly && !core.Text(q.Input, 700)) {
		return empty, core.Denied
	}
	if p.Service.Transport == "a2a" {
		return p.callPeer(ctx, d, q)
	}
	if c := p.Service.Extension; c != nil {
		if !c.Allows(q.User) {
			return empty, core.Denied
		}
		opt, e := extensions.ParseOptions(*c, q.Arguments)
		if e != nil {
			return empty, e
		}
		res, e := extensions.Run(ctx, *c, plugin.Request{Input: q.Input, Writable: opt.Writable, Files: opt.Files}, q.CheckOnly, q.Delta)
		return ToolResult{Text: res.Text, Files: res.Files}, e
	}
	if !q.CheckOnly && d.ValidateArguments(q.Arguments) != nil {
		return empty, core.Bad("工具参数与已登记的类型或范围不符")
	}
	httpClient := p.client
	if httpClient == nil {
		httpClient = netpolicy.ServiceClient(18 * time.Second)
	}
	hc := *httpClient
	hc.Transport = toolTransport{base: httpClient.Transport, key: p.Service.Key, endpoint: p.Service.Endpoint, legacy: p.Service.Transport == "sse", postPath: p.Service.PostPath}
	defer httpClient.CloseIdleConnections()
	timeout := p.Service.Timeout
	if timeout <= 0 || timeout > 45 {
		timeout = 30
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "zhiheng", Version: config.Version}, &mcp.ClientOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	var transport mcp.Transport
	switch p.Service.Transport {
	case "stdio":
		bin, e := os.Executable()
		if e != nil {
			return empty, core.Denied
		}
		cmd := exec.CommandContext(ctx, bin, "mcp-stdio", p.Service.Module, p.Service.Digest)
		cmd.Env = []string{"GOMEMLIMIT=128MiB", "GOMAXPROCS=1"}
		cmd.Dir = "/"
		cmd.Stderr = io.Discard
		cmd.WaitDelay = time.Second
		transport = &mcp.CommandTransport{Command: cmd, MaxLineLength: 1 << 20, TerminateDuration: 400 * time.Millisecond}
	case "sse":
		transport = &mcp.SSEClientTransport{Endpoint: p.Service.Endpoint, HTTPClient: &hc, MaxEventSize: 1 << 20}
	case "", "streamable_http":
		transport = &mcp.StreamableClientTransport{Endpoint: p.Service.Endpoint, HTTPClient: &hc, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: 1 << 20}
	default:
		return empty, core.Denied
	}
	session, e := client.Connect(ctx, transport, nil)
	if e != nil {
		return empty, providerFailure(ctx)
	}
	defer session.Close()
	found := false
	args := &mcp.ListToolsParams{}
	for page := 0; page < 8 && !found; page++ {
		list, e := session.ListTools(ctx, args)
		if e != nil || list == nil {
			return empty, providerFailure(ctx)
		}
		for _, t := range list.Tools {
			if t != nil && t.Name == q.Name {
				if !matchesTool(t, d) {
					return empty, core.Fail(409, "工具只读声明或参数结构与登记内容不匹配")
				}
				found = true
				break
			}
		}
		if list.NextCursor == "" {
			break
		}
		args.Cursor = list.NextCursor
	}
	if !found {
		return empty, core.Fail(409, "工具未在已批准服务中发布")
	}
	if q.CheckOnly {
		return empty, nil
	}
	if e := ctx.Err(); e != nil {
		return empty, providerFailure(ctx)
	}
	params := map[string]any{}
	for k, v := range q.Arguments {
		params[k] = v
	}
	params[d.Input] = q.Input
	params[d.Login] = q.User.Login
	params[d.Department] = q.User.Dept
	call := &mcp.CallToolParams{Name: q.Name, Arguments: params}
	if p.Service.DelegationSeed != "" {
		if q.Assertion == "" {
			return empty, core.Denied
		}
		call.Meta = mcp.Meta{delegation.MetaKey: q.Assertion}
	}
	result, e := session.CallTool(ctx, call)
	if e != nil || result == nil || result.IsError || (len(result.Content) == 0 && result.StructuredContent == nil) || len(result.Content) > 32 {
		return empty, providerFailure(ctx)
	}
	var lines []string
	for _, c := range result.Content {
		v, ok := c.(*mcp.TextContent)
		if !ok || v == nil {
			return empty, core.Fail(502, "仅支持工具的文本结果")
		}
		lines = append(lines, v.Text)
	}
	var structured json.RawMessage
	if result.StructuredContent != nil {
		b, e := json.Marshal(result.StructuredContent)
		if e != nil || len(b) > 64<<10 || q.Assertion != "" && strings.Contains(string(b), q.Assertion) || p.Service.Key != "" && strings.Contains(string(b), p.Service.Key) {
			return empty, core.Fail(502, "结构化结果无法安全展示")
		}
		structured = b
		if len(lines) == 0 {
			lines = append(lines, "已取得结构化工具结果")
		}
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	if text == "" || q.Assertion != "" && strings.Contains(text, q.Assertion) || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > 16000 || p.Service.Key != "" && strings.Contains(text, p.Service.Key) {
		return empty, core.Fail(502, "工具结果无法安全展示")
	}
	return ToolResult{Text: text, Structured: structured}, nil
}
