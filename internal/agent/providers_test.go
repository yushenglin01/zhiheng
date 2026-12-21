package agent

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zhiheng/internal/config"
)

func TestNativeAdapters(t *testing.T) {
	rows := []struct{ protocol, path, key, body, single, stream string }{
		{"anthropic", "/messages", "x-api-key", "system", `{"content":[{"type":"thinking","text":"private"},{"type":"text","text":"结果"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`,
			`{"type":"message_start","message":{"usage":{"input_tokens":5}}}
{"type":"content_block_start","content_block":{"type":"text"}}
{"type":"content_block_delta","delta":{"type":"text_delta","text":"结"}}
{"type":"content_block_delta","delta":{"type":"text_delta","text":"果"}}
{"type":"content_block_stop"}
{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}
{"type":"message_stop"}`},
		{"gemini", "/models/model-a:", "x-goog-api-key", "systemInstruction", `{"candidates":[{"content":{"parts":[{"thought":true,"text":"private"},{"text":"结果"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"thoughtsTokenCount":1}}`, `{"candidates":[{"content":{"parts":[{"text":"结"}]}}]}
{"candidates":[{"content":{"parts":[{"text":"果"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":2}}`},
		{"dashscope", "/services/aigc/text-generation/generation", "Authorization", "parameters", `{"output":{"choices":[{"message":{"content":"结果"},"finish_reason":"stop"}]},"usage":{"input_tokens":5,"output_tokens":2}}`, `{"output":{"choices":[{"message":{"content":"结"},"finish_reason":"null"}]}}
{"output":{"choices":[{"message":{"content":"果"},"finish_reason":"stop"}]},"usage":{"input_tokens":5,"output_tokens":2}}`},
		{"ollama", "/api/chat", "Authorization", "options", `{"message":{"content":"结果"},"done":true,"done_reason":"stop","prompt_eval_count":5,"eval_count":2}`, `{"message":{"content":"结"},"done":false}
{"message":{"content":"果"},"done":true,"done_reason":"stop","prompt_eval_count":5,"eval_count":2}`},
	}
	for _, tc := range rows {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", tc.protocol, stream), func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					raw, _ := io.ReadAll(r.Body)
					var data fields
					key := "unit-key"
					if tc.key == "Authorization" {
						key = "Bearer " + key
					}
					if json.Unmarshal(raw, &data) != nil || data[tc.body] == nil || !strings.HasPrefix(r.URL.Path, tc.path) || r.Header.Get(tc.key) != key || strings.Contains(r.URL.String(), "unit-key") || !strings.Contains(string(raw), "核对") {
						t.Error("protocol mismatch")
					}
					if tc.protocol == "anthropic" && r.Header.Get("anthropic-version") == "" {
						t.Error("missing version")
					}
					if !stream {
						fmt.Fprint(w, tc.single)
						return
					}
					if tc.protocol == "dashscope" && (r.Header.Get("X-DashScope-SSE") != "enable" || !strings.Contains(string(raw), "incremental_output")) {
						t.Error("not incremental")
					}
					if tc.protocol == "ollama" {
						w.Header().Set("Content-Type", "application/x-ndjson")
						fmt.Fprintln(w, tc.stream)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					for _, line := range strings.Split(tc.stream, "\n") {
						fmt.Fprintf(w, "data: %s\n\n", line)
					}
				}))
				defer srv.Close()
				var u Usage
				var partial string
				m := Remote{URL: srv.URL, Model: "model-a", Key: "unit-key", Stream: stream, Service: config.ModelService{Protocol: tc.protocol}, Observe: func(v Usage) { u = v }}
				out, err := m.Chat(t.Context(), ChatInput{Message: "核对", Delta: func(s string) error { partial += s; return nil }})
				if err != nil || out.Text != "结果" || stream && partial != out.Text || u.Input == nil || u.Output == nil || *u.Input != 5 || *u.Output != 2 {
					t.Fatalf("response mismatch %+v %q %v %v", out, partial, u, err)
				}
				if stream {
					acc := modelReply{remote: m}
					if err := acc.read(t.Context(), strings.NewReader("")); err == nil {
						t.Error("incomplete accepted")
					}
				}
			})
		}
	}
}
func TestNativeGuards(t *testing.T) {
	for protocol, bad := range map[string]string{
		"anthropic": `{"type":"content_block_start","content_block":{"type":"tool_use"}}`,
		"gemini":    `{"candidates":[{"content":{"parts":[{"functionCall":{}}]},"finishReason":"STOP"}]}`,
		"dashscope": `{"output":{"choices":[{"message":{"tool_calls":[{}]},"finish_reason":"stop"}]}}`,
		"ollama":    `{"done":true,"done_reason":"length","message":{"content":"text"}}`,
		"openai":    `{"choices":[{"message":{"content":"text","tool_calls":[{}]}}]}`,
	} {
		x := modelReply{remote: Remote{Service: config.ModelService{Protocol: protocol}}, started: true}
		if x.parse([]byte(bad), true) == nil {
			t.Error("unsafe frame", protocol)
		}
	}
	msg := []message{{"system", "system"}, {"user", "question"}}
	m := Remote{Service: config.ModelService{Protocol: "gemini", ContextLimit: 512}}
	if _, e := m.request(msg, 512, true, nil); e == nil {
		t.Fatal("no limit")
	}
	m.Service.ContextLimit = 0
	if _, e := m.request(msg, 128, true, []Attachment{{MIME: "image/jpeg", Data: []byte("a")}}); e == nil {
		t.Fatal("unapproved attachment")
	}
}
func TestModelDiscovery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"other"},{"id":"private"},{"id":"allowed"},{"id":"private"}]}`)
	}))
	defer srv.Close()
	p := config.ModelService{Name: "private", Endpoint: srv.URL, AllowedModels: []string{"allowed"}}
	if _, e := Discover(t.Context(), p); e == nil {
		t.Fatal("unapproved provider")
	}
	p.Discover = true
	names, e := Discover(t.Context(), p)
	if e != nil || strings.Join(names, ",") != "allowed,private" {
		t.Fatal(names, e)
	}
}

func TestReasoningEffortIsOptIn(t *testing.T) {
	m := Remote{Service: config.ModelService{Effort: "high"}}
	msgs := []message{{"system", "企业助手"}, {"user", "请求"}}
	if _, err := m.request(msgs, 400, true, nil); err == nil {
		t.Fatal("sent unsupported reasoning")
	}
	m.Service.Reasoning = true
	v, err := m.request(msgs, 400, true, nil)
	if err != nil || v.body["reasoning_effort"] != "high" || v.body["max_completion_tokens"] != 400 || v.body["max_tokens"] != nil || v.body["temperature"] != nil {
		t.Fatal(v, err)
	}
	m.Service.Effort = "oops"
	if _, err = m.request(msgs, 400, true, nil); err == nil {
		t.Fatal("invalid intensity")
	}
}
