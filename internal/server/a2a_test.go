package server

import (
	"encoding/json"
	"testing"
)

func TestPeerMessageBoundToCredential(t *testing.T) {
	var p peerSend
	if err := json.Unmarshal([]byte(`{"message":{"kind":"message","messageId":"m1","role":"user","metadata":{"skillId":"2"},"parts":[{"kind":"text","text":"问题"}]}}`), &p); err != nil {
		t.Fatal(err)
	}
	v := devToken{ID: 1, AgentIDs: []int64{2}}
	_, a, x, e := p.input(&v)
	if e != nil || a.Question != "问题" || !jobID.MatchString(x.ID) {
		t.Fatal(e)
	}
	v.ID = 2
	_, b, y, e := p.input(&v)
	if e != nil || a.Key == b.Key || x.ID == y.ID {
		t.Fatal("shared task")
	}
	v.AgentIDs = []int64{3}
	if _, _, _, e = p.input(&v); e == nil {
		t.Fatal("another employee")
	}
	v.AgentIDs = []int64{2}
	src := int64(2)
	p.Message.Metadata.Source = &src
	if _, _, _, e = p.input(&v); e == nil {
		t.Fatal("ungranted source")
	}
	for _, bad := range []string{"", "null", "{}", "1.1", "true"} {
		if validRPCID([]byte(bad)) {
			t.Fatal(bad)
		}
	}
}
