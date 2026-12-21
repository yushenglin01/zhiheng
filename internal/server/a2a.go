package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// A2A JSON-RPC v0.3.0. The public document describes a transport only.
// Never infer the externally advertised API from Host or forwarding headers.
func (a *App) agentCard(r *request) (any, error) {
	if !a.Cfg.Services.A2A {
		return nil, core.Missing
	}
	root := a.Cfg.PublicURL + "/api"
	if a.spaceID > 0 {
		root += "/w/" + strconv.FormatInt(a.spaceID, 10)
	}
	skills := []obj{}
	if len(r.Request.Header.Values("Authorization")) != 0 {
		u, err := a.tokenActor(r)
		if err != nil {
			return nil, err
		}
		r.Actor = u
		for _, id := range r.Token.AgentIDs {
			cfg, _, err := a.resolveEmployee(r.DB, u, id, 0)
			if err != nil {
				continue
			}
			switch cfg.Skill.Kind {
			case "data":
				if !slices.Contains(r.Token.Scopes, "ask") || len(r.Token.SourceIDs) == 0 || cfg.Agent.SourceID != nil && !slices.Contains(r.Token.SourceIDs, *cfg.Agent.SourceID) {
					continue
				}
			case "knowledge":
				if !slices.Contains(r.Token.Scopes, "search") {
					continue
				}
			case "chat":
			default:
				continue
			}
			skills = append(skills, obj{"id": strconv.FormatInt(id, 10), "name": cfg.Agent.Name, "description": "使用 message.metadata.skillId 指定此员工。" + cfg.Skill.Name, "tags": []string{cfg.Skill.Kind}})
		}
		if e := r.tokenFresh(r.DB, false); e != nil {
			return nil, e
		}
	}
	return obj{"protocolVersion": "0.3.0", "name": "知衡", "description": "授权范围内的内网数字员工", "url": root + "/a2a", "version": config.Version, "preferredTransport": "JSONRPC", "capabilities": obj{"streaming": true, "pushNotifications": false}, "defaultInputModes": []string{"text/plain"}, "defaultOutputModes": []string{"text/plain"}, "skills": skills,
		"securitySchemes": obj{"access": obj{"type": "http", "scheme": "bearer"}}, "security": []obj{{"access": []string{}}}}, nil
}

type peerRef struct{ ID, Message, Context string }
type rpcCall struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}
type peerQuery struct {
	ID       string          `json:"id"`
	History  int             `json:"historyLength"`
	Metadata json.RawMessage `json:"metadata"`
}
type peerSend struct {
	Message struct {
		ID      string `json:"messageId"`
		Context string `json:"contextId"`
		Task    string `json:"taskId"`
		Kind    string `json:"kind"`
		Role    string `json:"role"`
		Parts   []struct {
			Kind     string          `json:"kind"`
			Text     string          `json:"text"`
			Metadata json.RawMessage `json:"metadata"`
		} `json:"parts"`
		Metadata struct {
			Skill     json.Number `json:"skillId"`
			Selection int64       `json:"agentSkillId"`
			Source    *int64      `json:"sourceId"`
		} `json:"metadata"`
	} `json:"message"`
	Configuration struct {
		Blocking bool            `json:"blocking"`
		History  int             `json:"historyLength"`
		Modes    []string        `json:"acceptedOutputModes"`
		Push     json.RawMessage `json:"pushNotificationConfig"`
	} `json:"configuration"`
	Metadata json.RawMessage `json:"metadata"`
}

func rpcError(id json.RawMessage, code int, desc string) obj {
	return obj{"jsonrpc": "2.0", "id": id, "error": obj{"code": code, "message": desc}}
}
func rpcResult(id json.RawMessage, v any) obj { return obj{"jsonrpc": "2.0", "id": id, "result": v} }
func decodeRPC(raw json.RawMessage, v any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return len(raw) > 0 && raw[0] == '{' && d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}
func validRPCID(id json.RawMessage) bool {
	if len(id) < 1 || len(id) > 134 {
		return false
	}
	if id[0] == '"' {
		var s string
		return json.Unmarshal(id, &s) == nil && core.Text(s, 128)
	}
	_, err := strconv.ParseInt(string(id), 10, 64)
	return err == nil
}

var peerID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func (p peerSend) input(t *devToken) (int64, runInput, peerRef, error) {
	m := p.Message
	var v runInput
	if m.Kind != "message" || m.Role != "user" || m.Task != "" || !peerID.MatchString(m.ID) || m.Context != "" && !peerID.MatchString(m.Context) || len(m.Parts) < 1 || len(m.Parts) > 16 || p.Configuration.History < 0 || m.Metadata.Selection < 0 {
		return 0, v, peerRef{}, core.Bad("需要全新的用户消息和有效的消息标识")
	}
	id, err := m.Metadata.Skill.Int64()
	if err != nil || id <= 0 || !slices.Contains(t.AgentIDs, id) {
		return 0, v, peerRef{}, core.Denied
	}
	parts := []string{}
	for _, part := range m.Parts {
		if part.Kind != "text" || strings.TrimSpace(part.Text) == "" {
			return 0, v, peerRef{}, core.Bad("只接受纯文本消息")
		}
		parts = append(parts, part.Text)
	}
	v.Question = strings.Join(parts, "\n")
	v.SourceID = m.Metadata.Source
	v.SkillID = m.Metadata.Selection
	if v.SourceID != nil && (!slices.Contains(t.Scopes, "ask") || !slices.Contains(t.SourceIDs, *v.SourceID)) {
		return 0, v, peerRef{}, core.Denied
	}
	v.Key = tokenHash(fmt.Sprintf("a2a/%d/%s", t.ID, m.ID))
	cid := m.Context
	if cid == "" {
		cid = tokenHash("ctx/" + v.Key)[:32]
	}
	return id, v, peerRef{tokenHash("task/" + v.Key), m.ID, cid}, nil
}
func (a *App) agentRPC(r *request) (any, error) {
	if !a.Cfg.Services.A2A {
		return nil, core.Missing
	}
	u, e := a.tokenActor(r)
	if e != nil {
		return nil, e
	}
	r.Actor = u
	var c rpcCall
	raw, err := io.ReadAll(io.LimitReader(r.Request.Body, 64*1024+1))
	if err != nil || len(raw) > 64*1024 || !utf8.Valid(raw) || !json.Valid(raw) {
		return rpcError(nil, -32700, "Parse error"), nil
	}
	if !decodeRPC(raw, &c) || c.Version != "2.0" || !validRPCID(c.ID) || c.Method == "" {
		return rpcError(nil, -32600, "Invalid Request"), nil
	}
	var q peerQuery
	stream := c.Method == "message/stream" || c.Method == "tasks/resubscribe"
	var send peerSend
	if c.Method == "message/send" || c.Method == "message/stream" {
		if !decodeRPC(c.Params, &send) {
			return rpcError(c.ID, -32602, "Invalid params"), nil
		}
	}
	blocking := send.Configuration.Blocking
	if stream || blocking {
		if !a.limiter.Take("a2a-wait:"+r.Actor.Login, 60, time.Minute) {
			return rpcError(c.ID, -32000, "Too many long requests"), nil
		}
		select {
		case a.streamSlots <- struct{}{}:
			defer func() { <-a.streamSlots }()
		default:
			return rpcError(c.ID, -32000, "Stream capacity exceeded"), nil
		}
	}
	switch c.Method {
	case "message/send", "message/stream":
		p := send
		if len(p.Configuration.Push) > 0 {
			return rpcError(c.ID, -32003, "Push notifications not supported"), nil
		}
		if modes := p.Configuration.Modes; len(modes) > 0 && !slices.Contains(modes, "text/plain") && !slices.Contains(modes, "text") {
			return rpcError(c.ID, -32005, "Content type not supported"), nil
		}
		id, input, ref, e := p.input(r.Token)
		if e != nil {
			return rpcError(c.ID, -32602, "Invalid message or ungranted skill"), nil
		}
		_, e = a.submitEmployee(r, id, input, ref)
		if e != nil {
			status, desc := core.Public(e)
			code := -32602
			if status >= 500 {
				code = -32603
			}
			if status == 429 {
				code = -32000
			}
			return rpcError(c.ID, code, desc), nil
		}
		q.ID = ref.ID
		q.History = p.Configuration.History
	case "tasks/get", "tasks/cancel", "tasks/resubscribe":
		if !decodeRPC(c.Params, &q) || q.History < 0 || len(q.ID) != 64 || !peerID.MatchString(q.ID) {
			return rpcError(c.ID, -32602, "Invalid params"), nil
		}
	default:
		return rpcError(c.ID, -32601, "Method not found"), nil
	}
	if c.Method == "tasks/cancel" {
		d, e := a.peerRun(r, q.ID)
		if e != nil {
			return rpcError(c.ID, -32001, "Task not found"), nil
		}
		if _, err := a.cancelEmployee(r, d.ID); err != nil {
			return rpcError(c.ID, -32002, "Task cannot be canceled"), nil
		}
	}
	return a.waitPeer(r, c.ID, q, stream, blocking)
}
func (a *App) peerRun(r *request, task string) (AgentRun, error) {
	var d AgentRun
	err := r.DB.Where("peer_task=? AND token_id=? AND user_id=? AND user_revision=?", task, r.Token.ID, r.Actor.ID, r.Actor.Revision).Take(&d).Error
	if err != nil {
		return d, err
	}
	if !r.Token.permits(d) {
		return d, core.Denied
	}
	return d, r.tokenFresh(r.DB, false)
}
func peerState(v string) string {
	switch v {
	case "queued":
		return "submitted"
	case "pending", "running":
		return "working"
	case "succeeded":
		return "completed"
	case "rejected", "denied":
		return "rejected"
	case "cancelled":
		return "canceled"
	default:
		return "failed"
	}
}
func textPart(s string) []obj { return []obj{{"kind": "text", "text": s}} }
func (a *App) peerResult(r *request, d AgentRun, history int) (obj, error) {
	_, who, e := a.authorizeRun(r.DB, r.Actor, d)
	if e != nil {
		return nil, e
	}
	status := obj{"state": peerState(d.State)}
	task := obj{"kind": "task", "id": d.PeerTask, "contextId": d.PeerContext, "status": status}
	if d.State == "pending" {
		task["metadata"] = obj{"awaitingReview": true}
	}
	if history > 0 {
		task["history"] = []obj{{"kind": "message", "role": "user", "messageId": d.PeerMessage, "parts": textPart(d.Question)}}
	}
	if d.State == "succeeded" {
		var answer aiAnswer
		if json.Unmarshal([]byte(d.Output), &answer) != nil {
			return nil, core.Conflict
		}
		if err := a.verifyAnswer(r.Ctx(), r.DB, who, d, answer); err != nil {
			return nil, err
		}
		if err := r.Audit(r.DB, "a2a.read", fmt.Sprintf("#%d", d.ID)); err != nil {
			return nil, err
		}
		task["artifacts"] = []obj{{"artifactId": d.PeerTask + "-answer", "parts": textPart(answer.Text)}}
	}
	return task, store.Fresh(r.DB, who)
}
func (a *App) waitPeer(r *request, id json.RawMessage, q peerQuery, stream, blocking bool) (any, error) {
	until := time.Now().Add(50 * time.Second)
	started := false
	last := ""
	emit := func(data obj) error {
		if !started {
			r.Header("Content-Type", "text/event-stream; charset=utf-8")
			r.Header("X-Accel-Buffering", "no")
			r.Status(http.StatusOK)
			started = true
		}
		if _, err := fmt.Fprintf(r.Writer, "data: %s\n\n", core.JSON(data)); err != nil {
			return err
		}
		r.Writer.Flush()
		return nil
	}
	for {
		d, e := a.peerRun(r, q.ID)
		if e != nil {
			code := -32001
			if !errors.Is(e, gorm.ErrRecordNotFound) && !errors.Is(e, core.Denied) && e != invalidToken {
				code = -32603
			}
			out := rpcError(id, code, "Task not available")
			if started {
				return nil, emit(out)
			}
			return out, nil
		}
		state := peerState(d.State)
		terminal := state != "submitted" && state != "working"
		paused := d.State == "pending" || time.Now().After(until)
		if last != d.State || paused {
			task, e := a.peerResult(r, d, q.History)
			if e != nil {
				out := rpcError(id, -32001, "Task not available")
				if started {
					return nil, emit(out)
				}
				return out, nil
			}
			if !stream {
				if !blocking || terminal || paused {
					return rpcResult(id, task), nil
				}
			} else {
				if !started {
					if e := emit(rpcResult(id, task)); e != nil {
						return nil, e
					}
					if terminal {
						return nil, nil
					}
				} else {
					if artifacts, ok := task["artifacts"].([]obj); ok {
						for _, file := range artifacts {
							update := obj{"kind": "artifact-update", "taskId": q.ID, "contextId": d.PeerContext, "artifact": file, "append": false, "lastChunk": true}
							if e := emit(rpcResult(id, update)); e != nil {
								return nil, e
							}
						}
					}
				}
				if terminal || paused || last != "" {
					update := obj{"kind": "status-update", "taskId": q.ID, "contextId": d.PeerContext, "status": task["status"], "final": terminal || paused}
					if e := emit(rpcResult(id, update)); e != nil {
						return nil, e
					}
				}
				if terminal || paused {
					return nil, nil
				}
			}
			last = d.State
		}
		select {
		case <-r.Ctx().Done():
			return nil, r.Ctx().Err()
		case <-time.After(450 * time.Millisecond):
		}
	}
}
