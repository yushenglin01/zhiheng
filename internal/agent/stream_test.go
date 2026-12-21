package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zhiheng/internal/core"
)

func fragment(text, finish string) string {
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":%q}]}\r\n\r\n", text, finish)
}
func TestStreamingText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Stream  bool
			Options struct {
				Usage bool `json:"include_usage"`
			} `json:"stream_options"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil || !q.Stream || !q.Options.Usage || r.Header.Get("Authorization") != "Bearer private" {
			t.Error("invalid streaming envelope")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fmt.Fprint(w, ": ping\n\n", fragment("经营", ""), fragment("概览", "stop"), "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	var parts []string
	var usage Usage
	m := Remote{URL: server.URL, Key: "private", Model: "test", Stream: true, Observe: func(u Usage) { usage = u }}
	v, e := m.Chat(t.Context(), ChatInput{Message: "演示", Delta: func(part string) error { parts = append(parts, part); return nil }})
	if e != nil || v.Text != "经营概览" || len(parts) != 2 || usage.Input == nil || usage.Output == nil || *usage.Input != 10 || *usage.Output != 2 {
		t.Fatalf("wrong output %v %v", v, e)
	}
}
func TestBrokenStream(t *testing.T) {
	done := "data: [DONE]\n\n"
	m := Remote{Key: "private-key"}
	for name, payload := range map[string]string{
		"truncated":            fragment("ok", "stop"),
		"no stop":              fragment("ok", "") + done,
		"empty":                done,
		"call":                 "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{}]}}]}\n\n" + done,
		"over":                 fragment(strings.Repeat("x", 16001), "stop") + done,
		"invalid":              fragment("failed", "length") + done,
		"secret across chunks": fragment("prefix pri", "") + fragment("vate-", "") + fragment("key", "stop") + done,
	} {
		t.Run(name, func(t *testing.T) {
			visible := ""
			out, e := m.parseStream(t.Context(), strings.NewReader(payload), func(part string) error { visible += part; return nil })
			if e == nil || Retryable(e) || out.Text != "" || strings.Contains(visible, "pri") {
				t.Fatal("unsafe output", e)
			}
		})
	}
	_, e := m.parseStream(t.Context(), strings.NewReader(fragment("stream", "stop")+done), func(string) error { return context.Canceled })
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestFailoverBoundaries(t *testing.T) {
	for status, want := range map[int]bool{400: false, 401: false, 403: false, 404: false, 429: true, 500: true, 503: true, 504: true} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, e := (Remote{URL: s.URL, Model: "demo"}).Chat(t.Context(), ChatInput{Message: "test"})
		s.Close()
		if e == nil || Retryable(e) != want {
			t.Fatal(status, e)
		}
		if code, _ := core.Public(e); code == 500 {
			t.Fatal("missing status", status)
		}
	}
}
