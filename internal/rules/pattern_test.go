package rules

import (
	"testing"
	"time"
)

func TestClock(t *testing.T) {
	london := Filter{Zone: "Europe/London", Expression: "30 9 * * MON-FRI", Rate: 1}
	start := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	n, e := london.Next(start)
	if e != nil || n != time.Date(2026, 7, 6, 8, 30, 0, 0, time.UTC) {
		t.Fatal(n, e)
	}
	for _, bad := range []string{"@every 1s", "x x * * *", "CRON_TZ=UTC 0 9 * * *", "1 1 31 2 *", "* * * *"} {
		london.Expression = bad
		if london.Validate("cron") == nil {
			t.Error(bad)
		}
	}
}
func TestEventMatch(t *testing.T) {
	e := Event{Message: Message{Topic: "channel_message", Channel: "feishu", Sender: "alice", Content: "Monday Roi {{sender}}", EventID: "work-1"}}
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
	if got, err := e.Expand("{{content}} {{sender}}"); err != nil || got != "Monday Roi {{sender}} alice" {
		t.Fatal(got, err)
	}
	for _, s := range []string{"{{secret}}", "{{ x }}", "{{notclosed", "{{sender.email}}"} {
		if _, err := e.Expand(s); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	f := Filter{Rate: 10, Channel: "feishu", Sender: "alice"}
	if !f.Match("channel_message", e) || f.Match("webhook", e) || f.Match("unknown", e) {
		t.Fatal("routing")
	}
	f.Channel = "wecom"
	if f.Match("channel_message", e) {
		t.Fatal("cross-channel routing")
	}
	f = Filter{Contains: "ROI", Rate: 1}
	if !f.Match("content_match", e) {
		t.Fatal("case insensitive")
	}
	e.Bot = true
	if f.Match("content_match", e) {
		t.Fatal("self loop")
	}
	e.Topic = "agent_lifecycle"
	if e.Validate() == nil {
		t.Fatal("forged internal event")
	}
}
