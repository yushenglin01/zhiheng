// End-to-end ACP test peer. Runs both as a WASI module and as a dedicated
// offline Linux process. Bare stdio with no platform environment or mounts.
package main

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"time"
)

type obj = map[string]any

const session = "test-session"

type msg struct {
	ID     int
	Method string
	Error  json.RawMessage
	Result struct {
		Content string
		Outcome struct {
			Outcome string
			Option  string `json:"optionId"`
		}
	}
	Params struct {
		ProtocolVersion    int
		ClientCapabilities struct {
			FS struct {
				ReadTextFile  bool
				WriteTextFile bool
			}
			Terminal bool
		}
		Cwd        string
		MCPServers []any
		SessionID  string
		Prompt     []struct {
			Type string
			Text string
		}
	}
}

var input = bufio.NewScanner(os.Stdin)
var output = json.NewEncoder(os.Stdout)

func read() msg {
	var m msg
	if !input.Scan() || json.Unmarshal(input.Bytes(), &m) != nil {
		os.Exit(1)
	}
	return m
}
func reply(m msg, result obj) { output.Encode(obj{"jsonrpc": "2.0", "id": m.ID, "result": result}) }
func call(id int, method string, p obj) msg {
	p["sessionId"] = session
	output.Encode(obj{"jsonrpc": "2.0", "id": id, "method": method, "params": p})
	m := read()
	if m.ID != id {
		os.Exit(1)
	}
	return m
}
func send(kind, text string) {
	output.Encode(obj{"jsonrpc": "2.0", "method": "session/update", "params": obj{"sessionId": session, "update": obj{"sessionUpdate": kind, "content": obj{"type": "text", "text": text}}}})
}
func main() {
	if os.Getenv("ZH_SECRET") != "" || os.Getenv("ZH_DB_PASSWORD") != "" {
		return
	}
	for _, path := range []string{"/etc/zhiheng/services.json", "/projects/private.txt", "/var/run/docker.sock"} {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	init := read()
	if init.Method != "initialize" || init.Params.ProtocolVersion != 1 || init.Params.ClientCapabilities.Terminal {
		return
	}
	reply(init, obj{"protocolVersion": 1, "agentCapabilities": obj{}, "authMethods": []any{}})
	start := read()
	if start.Method != "session/new" || start.Params.Cwd != "/workspace" || start.Params.MCPServers == nil || len(start.Params.MCPServers) > 0 {
		return
	}
	reply(start, obj{"sessionId": session})
	p := read()
	if p.Method != "session/prompt" || p.Params.SessionID != session || p.Params.Prompt[0].Type != "text" {
		return
	}
	if p.Params.Prompt[0].Text == "系统连通性验证。请仅回复大写 OK" && !init.Params.ClientCapabilities.FS.ReadTextFile && !init.Params.ClientCapabilities.FS.WriteTextFile {
		send("agent_message_chunk", "OK")
		reply(p, obj{"stopReason": "end_turn"})
		return
	}
	if p.Params.Prompt[0].Text == "超时" {
		for {
		}
	}
	if call(31, "terminal/create", obj{}).Error == nil {
		return
	}
	if call(32, "fs/read_text_file", obj{"path": "/workspace/../private.txt"}).Error == nil {
		return
	}
	if call(33, "session/request_permission", obj{"options": []any{obj{"optionId": "ok", "kind": "allow_once"}, obj{"optionId": "deny", "kind": "reject_once"}}}).Result.Outcome.Option != "deny" {
		return
	}
	send("agent_thought_chunk", "never-display-internal-note")
	send("agent_message_chunk", "开始校对")
	if init.Params.ClientCapabilities.FS.ReadTextFile {
		if len(p.Params.Prompt) != 2 || !strings.Contains(p.Params.Prompt[1].Text, "/workspace/demo/file.go") {
			return
		}
		f := call(34, "fs/read_text_file", obj{"path": "/workspace/demo/file.go", "line": 2, "limit": 1})
		if strings.TrimSpace(f.Result.Content) != "original" {
			return
		}
	}
	write := call(35, "fs/write_text_file", obj{"path": "/workspace/demo/file.go", "content": "updated"})
	if init.Params.ClientCapabilities.FS.WriteTextFile != (write.Error == nil) {
		return
	}
	if call(36, "fs/write_text_file", obj{"path": "/etc/config", "content": "redirect"}).Error == nil {
		return
	}
	if p.Params.Prompt[0].Text == "进度" {
		time.Sleep(1100 * time.Millisecond)
	}
	send("agent_message_chunk", " · 校对完成")
	reply(p, obj{"stopReason": "end_turn"})
}
