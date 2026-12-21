package telemetry

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestStrictEnvelope(t *testing.T) {
	stamp := time.Unix(1800000000, 500).UTC()
	v := []Observation{{552321, "chat", "succeeded", stamp, stamp.Add(50 * time.Millisecond)}}
	b, e := payload("test-salt", 1, v)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"test-salt", "login", "department", "question", "requestId", "answer", "prompt", "run_id"} {
		if strings.Contains(string(b), s) {
			t.Fatal(s)
		}
	}
	again, _ := payload("test-salt", 1, v)
	other, _ := payload("test-salt", 2, v)
	if !bytes.Equal(again, b) || bytes.Equal(other, b) {
		t.Fatal("unstable IDs or shared trace across workspaces")
	}
	v[0].Kind = "private message"
	if _, err := payload("test-salt", 1, v); err == nil {
		t.Fatal("accepted arbitrary content")
	}
	for _, v := range []string{"null", "", `{"ok":true}`, `{"partialSuccess":{"rejectedSpans":"1"}}`, `{"partialSuccess":{"rejectedSpans":2}}`} {
		if accepted([]byte(v)) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{`{}`, `{"partialSuccess":{"rejectedSpans":"0"}}`} {
		if !accepted([]byte(v)) {
			t.Fatal(v)
		}
	}
}
