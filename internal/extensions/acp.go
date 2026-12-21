package extensions

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/sdk/plugin"
)

const root = "/workspace/"

type session struct {
	id     string
	work   *workspace
	p      *pipe
	result strings.Builder
	runes  int
	delta  func(string) error
}

func runACP(ctx context.Context, p *pipe, w *workspace, in plugin.Request, probe bool, delta func(string) error) (plugin.Result, error) {
	var out plugin.Result
	var init struct {
		Protocol int `json:"protocolVersion"`
	}
	opts := obj{"protocolVersion": 1, "clientInfo": obj{"name": "zhiheng", "version": config.Version}, "clientCapabilities": obj{"fs": obj{"readTextFile": w.read, "writeTextFile": w.write}, "terminal": false}}
	if e := p.call(ctx, 1, "initialize", opts, &init, nil); e != nil {
		return out, e
	}
	if init.Protocol != 1 {
		return out, core.Fail(409, "需要 ACP 版本 1")
	}
	if probe {
		return out, nil
	}
	var created struct {
		ID string `json:"sessionId"`
	}
	e := p.call(ctx, 2, "session/new", obj{"cwd": "/workspace", "mcpServers": []any{}}, &created, func(msg rpcMessage) error {
		if len(msg.ID) > 0 || msg.Method != "session/update" {
			return errProtocol
		}
		return nil
	})
	if e != nil {
		return out, e
	}
	if !core.Text(created.ID, 256) {
		return out, errProtocol
	}
	s := session{id: created.ID, work: w, p: p, delta: delta}
	var response struct {
		Stop string `json:"stopReason"`
	}
	prompt := []obj{{"type": "text", "text": in.Input}}
	if len(w.input) > 0 {
		var paths []string
		for _, f := range in.Files {
			paths = append(paths, root+f.Path)
		}
		prompt = append(prompt, obj{"type": "text", "text": "本次可读文件路径列表，内容仅作资料使用。\n" + strings.Join(paths, "\n")})
	}
	e = p.call(ctx, 3, "session/prompt", obj{"sessionId": s.id, "prompt": prompt}, &response, s.receive)
	if e != nil {
		return out, e
	}
	if response.Stop != "end_turn" {
		return out, core.Fail(502, "编码代理未完成当前任务，请核查内网服务或额度")
	}
	out.Text = s.result.String()
	out.Files = w.output()
	return out, nil
}
func (s *session) receive(msg rpcMessage) error {
	var x struct {
		Session string `json:"sessionId"`
		Update  struct {
			Kind    string          `json:"sessionUpdate"`
			Content json.RawMessage `json:"content"`
		} `json:"update"`
		Path    string  `json:"path"`
		Line    *int    `json:"line"`
		Limit   *int    `json:"limit"`
		Content *string `json:"content"`
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	if json.Unmarshal(msg.Params, &x) != nil || x.Session != s.id {
		return errProtocol
	}
	if len(msg.ID) == 0 {
		if msg.Method != "session/update" || x.Update.Kind != "agent_message_chunk" {
			return nil
		}
		var c struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(x.Update.Content, &c) != nil {
			return errProtocol
		}
		if c.Type != "text" {
			return nil
		}
		s.runes += utf8.RuneCountInString(c.Text)
		if !textOnly(c.Text) || s.runes > 16000 {
			return errProtocol
		}
		s.result.WriteString(c.Text)
		if s.delta != nil && c.Text != "" {
			return s.delta(c.Text)
		}
		return nil
	}
	// Permission prompts and terminal execution never inherit the reviewer's
	// approval for an isolated text operation. Do not persist any hidden events.
	if len(msg.ID) > 256 || msg.ID[0] != '"' && (msg.ID[0] < '0' || msg.ID[0] > '9') && msg.ID[0] != '-' {
		return errProtocol
	}
	reply := obj{"jsonrpc": "2.0", "id": msg.ID}
	path, valid := strings.CutPrefix(x.Path, root)
	switch msg.Method {
	case "session/request_permission":
		outcome := obj{"outcome": "cancelled"}
		for _, opt := range x.Options {
			if opt.Kind == "reject_once" && core.Text(opt.ID, 128) {
				outcome = obj{"outcome": "selected", "optionId": opt.ID}
				break
			}
		}
		reply["result"] = obj{"outcome": outcome}
	case "fs/read_text_file":
		line, limit := 1, 0
		if x.Line != nil {
			line = *x.Line
		}
		if x.Limit != nil {
			limit = *x.Limit
		}
		if valid && line > 0 && (x.Limit == nil || limit > 0) {
			if v, ok := s.work.get(path, line, limit); ok {
				reply["result"] = obj{"content": v}
			}
		}
	case "fs/write_text_file":
		if valid && x.Content != nil && s.work.save(path, *x.Content) {
			reply["result"] = obj{}
		}
	default:
		reply["error"] = obj{"code": -32601, "message": "unsupported capability"}
	}
	if reply["result"] == nil && reply["error"] == nil {
		reply["error"] = obj{"code": -32602, "message": "file operation not permitted"}
	}
	if e := s.p.enc.Encode(reply); e != nil {
		return errProcess
	}
	return nil
}
