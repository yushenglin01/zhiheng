package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
)

var invalidPeer = errors.New("invalid A2A response")

type peerPart struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}
type peerArtifact struct {
	ID    string     `json:"artifactId"`
	Parts []peerPart `json:"parts"`
}
type peerData struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Task      string         `json:"taskId"`
	Context   string         `json:"contextId"`
	Role      string         `json:"role"`
	Parts     []peerPart     `json:"parts"`
	Artifacts []peerArtifact `json:"artifacts"`
	Artifact  peerArtifact   `json:"artifact"`
	Append    bool           `json:"append"`
	Status    struct {
		State string `json:"state"`
	} `json:"status"`
}
type peerProgress struct {
	task, context, state string
	ordered              []string
	fragments            map[string]string
}

func (s *peerProgress) add(file peerArtifact, appendPart bool) error {
	if !core.Text(file.ID, 192) || len(file.Parts) == 0 || len(file.Parts) > 128 {
		return invalidPeer
	}
	if s.fragments == nil {
		s.fragments = map[string]string{}
	}
	if _, ok := s.fragments[file.ID]; !ok {
		if len(s.ordered) >= 32 {
			return invalidPeer
		}
		s.ordered = append(s.ordered, file.ID)
	}
	var b strings.Builder
	if appendPart {
		b.WriteString(s.fragments[file.ID])
	}
	for _, p := range file.Parts {
		if p.Kind != "text" || strings.ContainsRune(p.Text, 0) {
			return invalidPeer
		}
		b.WriteString(p.Text)
	}
	if b.Len() > 64<<10 {
		return invalidPeer
	}
	s.fragments[file.ID] = b.String()
	return nil
}
func (s *peerProgress) receive(id string, data []byte) error {
	var m struct {
		ID      string          `json:"id"`
		Version string          `json:"jsonrpc"`
		Error   json.RawMessage `json:"error"`
		Result  peerData        `json:"result"`
	}
	if !utf8.Valid(data) || json.Unmarshal(data, &m) != nil || m.ID != id || m.Version != "2.0" || len(m.Error) > 0 || s.state == "completed" {
		return invalidPeer
	}
	r := m.Result
	if r.Kind == "message" {
		if s.task != "" || r.Role != "agent" {
			return invalidPeer
		}
		s.state = "completed"
		return s.add(peerArtifact{"message", r.Parts}, false)
	}
	tid := r.Task
	if r.Kind == "task" {
		tid = r.ID
	}
	if !core.Text(tid, 128) || !core.Text(r.Context, 128) || s.task != "" && (tid != s.task || s.context != r.Context) {
		return invalidPeer
	}
	s.task = tid
	s.context = r.Context
	switch r.Kind {
	case "task":
		for _, file := range r.Artifacts {
			if e := s.add(file, false); e != nil {
				return e
			}
		}
	case "artifact-update":
		return s.add(r.Artifact, r.Append)
	case "status-update":
	default:
		return invalidPeer
	}
	switch r.Status.State {
	case "submitted", "working", "completed":
		s.state = r.Status.State
	default:
		return invalidPeer
	}
	return nil
}
func (s *peerProgress) events(id string, body io.Reader) error {
	limited := &io.LimitedReader{R: body, N: (1 << 20) + 1}
	in := bufio.NewScanner(limited)
	in.Buffer(make([]byte, 4096), 256<<10)
	var data []string
	count := 0
	for in.Scan() {
		line := in.Text()
		if line == "" && len(data) > 0 {
			count++
			if count > 512 || s.receive(id, []byte(strings.Join(data, "\n"))) != nil {
				return invalidPeer
			}
			data = nil
			if s.state == "completed" && limited.N > 0 {
				return nil
			}
		} else if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(line[5:], " "))
		}
	}
	if len(data) != 0 || count == 0 || in.Err() != nil || limited.N <= 0 {
		return invalidPeer
	}
	return nil
}

func (p PrivateTools) peerRequest(ctx context.Context, h *http.Client, method, id string, params map[string]any) (*http.Response, error) {
	verb, url := http.MethodPost, p.Service.Endpoint
	var body io.Reader
	if method == "" {
		verb = http.MethodGet
		url = strings.TrimSuffix(url, "/") + "/card"
	} else {
		raw, e := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "id": id, "params": params})
		if e != nil {
			return nil, e
		}
		body = bytes.NewReader(raw)
	}
	req, e := http.NewRequestWithContext(ctx, verb, url, body)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+p.Service.Key)
	req.Header.Set("Accept", "application/json")
	if method == "message/stream" {
		req.Header.Set("Accept", "text/event-stream")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, e := h.Do(req)
	if e != nil {
		return nil, e
	}
	if resp.StatusCode != 200 || resp.ContentLength > 1<<20 {
		resp.Body.Close()
		return nil, invalidPeer
	}
	return resp, nil
}
func (p PrivateTools) callPeer(ctx context.Context, d config.MCPDefinition, q ToolRequest) (ToolResult, error) {
	var empty ToolResult
	if len(q.Arguments) > 0 || q.Assertion != "" || !d.ReadOnly || d.PeerSkill == "" || len(p.Service.Key) < 24 || !strings.HasPrefix(p.Service.Endpoint, "https://") {
		return empty, core.Denied
	}
	seconds := p.Service.Timeout
	if seconds < 1 || seconds > 45 {
		seconds = 35
	}
	h := netpolicy.ServiceClient(time.Duration(seconds) * time.Second)
	if p.client != nil {
		h = p.client
	}
	defer h.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	if q.CheckOnly {
		r, err := p.peerRequest(ctx, h, "", "", nil)
		if err != nil {
			return empty, providerFailure(ctx)
		}
		defer r.Body.Close()
		var card struct {
			Skills []struct {
				ID string `json:"id"`
			} `json:"skills"`
			Protocol     string `json:"protocolVersion"`
			Capabilities struct {
				Streaming bool `json:"streaming"`
			} `json:"capabilities"`
		}
		raw, e := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
		if e == nil && len(raw) <= 1<<20 && json.Unmarshal(raw, &card) == nil && card.Protocol == "0.3.0" && (!d.PeerStream || card.Capabilities.Streaming) {
			for _, v := range card.Skills {
				if v.ID == d.PeerSkill {
					return empty, nil
				}
			}
		}
		return empty, core.Fail(502, "对端名片未开放指定技能或协议不兼容")
	}
	id := q.Invocation
	if id == "" {
		id = config.Random(20)
	}
	// Forward only the reviewed question and configured peer skill.
	// Never forward the local session, user, department or headers supplied by a model.
	args := map[string]any{"message": map[string]any{"kind": "message", "role": "user", "messageId": id, "parts": []map[string]string{{"kind": "text", "text": q.Input}}, "metadata": map[string]string{"skillId": d.PeerSkill}}, "configuration": map[string]any{"blocking": true, "acceptedOutputModes": []string{"text/plain"}}}
	method := "message/send"
	if d.PeerStream {
		method = "message/stream"
	}
	var s peerProgress
	defer func() {
		if s.task == "" || s.state == "completed" || ctx.Err() == nil {
			return
		}
		release, stop := context.WithTimeout(context.WithoutCancel(ctx), 1500*time.Millisecond)
		defer stop()
		if resp, e := p.peerRequest(release, h, "tasks/cancel", config.Random(16), map[string]any{"id": s.task}); e == nil {
			resp.Body.Close()
		}
	}()
	for {
		rpcID := config.Random(12)
		resp, e := p.peerRequest(ctx, h, method, rpcID, args)
		if e != nil {
			return empty, providerFailure(ctx)
		}
		ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if ct == "text/event-stream" && method == "message/stream" {
			e = s.events(rpcID, resp.Body)
		} else if ct == "application/json" {
			var raw []byte
			raw, e = io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
			if len(raw) > 1<<20 {
				e = invalidPeer
			}
			if e == nil {
				e = s.receive(rpcID, raw)
			}
		} else {
			e = invalidPeer
		}
		resp.Body.Close()
		if e != nil {
			return empty, providerFailure(ctx)
		}
		if s.state == "completed" {
			break
		}
		if s.task == "" {
			return empty, providerFailure(ctx)
		}
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case <-time.After(800 * time.Millisecond):
		}
		method = "tasks/get"
		args = map[string]any{"id": s.task}
	}
	var lines []string
	for _, id := range s.ordered {
		lines = append(lines, s.fragments[id])
	}
	out := strings.TrimSpace(strings.Join(lines, "\n"))
	if out == "" || utf8.RuneCountInString(out) > 16000 || strings.Contains(out, p.Service.Key) {
		return empty, core.Fail(502, "对端未返回可安全展示的纯文本")
	}
	return ToolResult{Text: out}, nil
}
