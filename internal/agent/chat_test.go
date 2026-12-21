package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"zhiheng/internal/core"
)

func TestPrivateTextAdapter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		payload string
		want    int
	}{
		{"ok", 200, `{"choices":[{"message":{"content":" 已处理 "},"finish_reason":"stop"}]}`, 200},
		{"partial", 200, `{"choices":[{"message":{"content":"中断"},"finish_reason":"length"}]}`, 502},
		{"action", 200, `{"choices":[{"message":{"content":"run"},"finish_reason":"tool_calls"}]}`, 502},
		{"empty", 200, `{"choices":[]}`, 502}, {"malformed", 200, "secret", 502}, {"denied", 403, "secret", 502}, {"throttled", 429, "secret", 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer secret" {
					t.Error("unexpected request")
				}
				var p struct {
					Messages []struct{ Role, Content string }
					Model    string
				}
				if json.NewDecoder(r.Body).Decode(&p) != nil || p.Model != "private" || len(p.Messages) != 4 || p.Messages[2].Role != "assistant" || p.Messages[3].Content != "下一步" {
					t.Error("invalid history")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.payload))
			}))
			defer srv.Close()
			var adapter ChatProvider = Remote{URL: srv.URL + "/v1", Key: "secret", Model: "private"}
			out, e := adapter.Chat(context.Background(), ChatInput{Message: "下一步", History: []Turn{{"问题", "结果"}}})
			if e == nil {
				if tc.want != 200 || out.Text != "已处理" {
					t.Fatal("unexpected successful generation")
				}
				return
			}
			code, s := core.Public(e)
			if code != tc.want || strings.Contains(s, "secret") {
				t.Fatal("bad error type", code)
			}
		})
	}
}
func TestTextCancellationAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(50 * time.Millisecond) }))
	defer srv.Close()
	remote := Remote{URL: srv.URL, Model: "test"}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, e := remote.Chat(ctx, ChatInput{Message: "你好"}); !errors.Is(e, context.Canceled) {
		t.Fatal("cancel not propagated", e)
	}
	ctx, stop = context.WithTimeout(context.Background(), time.Millisecond)
	defer stop()
	_, e := remote.Chat(ctx, ChatInput{Message: "你好"})
	if code, _ := core.Public(e); code != 504 {
		t.Fatal(e)
	}
	if _, e := remote.Chat(context.Background(), ChatInput{Message: "你好", History: make([]Turn, 7)}); e == nil {
		t.Fatal("accepted unbounded history")
	}
}
