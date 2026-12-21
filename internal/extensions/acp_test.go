package extensions

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"zhiheng/internal/config"
	"zhiheng/sdk/plugin"
)

func TestACPTranscript(t *testing.T) {
	head := `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}
{"jsonrpc":"2.0","id":2,"result":{"sessionId":"this"}}
`
	end := `{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn"}}`
	chunk := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"this","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ok"}}}}
`
	run := func(messages string) (plugin.Result, string, error) {
		var data bytes.Buffer
		var deltas strings.Builder
		p := newPipe(strings.NewReader(messages), &data, func() {})
		r, e := invoke(context.Background(), p, config.Extension{Protocol: "acp"}, plugin.Request{Input: "ping"}, false, func(s string) error { deltas.WriteString(s); return nil })
		return r, deltas.String(), e
	}
	out, d, e := run(head + strings.ReplaceAll(chunk, "agent_message_chunk", "agent_thought_chunk") + chunk + chunk + end)
	if e != nil || d != "okok" || d != out.Text {
		t.Fatal(d, e)
	}
	for _, s := range []string{strings.Replace(head, "protocolVersion\":1", "protocolVersion\":3", 1) + chunk + end, head + strings.Replace(chunk, "this", "that", 1) + end, head + chunk + strings.Replace(end, "end_turn", "refusal", 1), head + chunk + strings.Replace(end, "3", "5", 1), head + strings.Repeat(chunk, 4100) + end} {
		if _, _, e := run(s); e == nil {
			t.Error("invalid session, completion or id accepted")
		}
	}
}
func TestPluginRejectsUndeclaredWrites(t *testing.T) {
	msgs := `{"jsonrpc":"2.0","id":1,"result":{"name":"notes","version":"1","protocol":"zhiheng.plugin.v1"}}
{"jsonrpc":"2.0","id":2,"result":{"text":"unexpected","files":[{"path":"demo.txt","content":"abc"}]}}`
	for _, write := range []bool{true, false} {
		var b bytes.Buffer
		pipe := newPipe(strings.NewReader(msgs), &b, func() {})
		out, e := invoke(context.Background(), pipe, config.Extension{Protocol: "plugin", Version: "1", Module: "notes", WriteFiles: true}, plugin.Request{Input: "note", Writable: write}, false, nil)
		if write && (e != nil || len(out.Files) != 1) || !write && (e == nil || len(out.Files) != 0) {
			t.Error("write permission not applied")
		}
	}
}
