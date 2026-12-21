package agent

import (
	"strings"
	"testing"
)

func TestPeerStreamRejectsCrossTaskAndMalformedResponses(t *testing.T) {
	task := `{"jsonrpc":"2.0","id":"r","result":{"id":"t","contextId":"c","kind":"task","status":{"state":"working"}}}`
	update := `{"jsonrpc":"2.0","id":"r","result":{"taskId":"t","contextId":"c","kind":"artifact-update","artifact":{"artifactId":"i","parts":[{"kind":"text","text":"答复"}]}}}`
	end := `{"jsonrpc":"2.0","id":"r","result":{"taskId":"t","contextId":"c","kind":"status-update","status":{"state":"completed"},"final":true}}`
	fixture := func(v string) string { return "data: " + task + "\n\ndata: " + v + "\n\ndata: " + end + "\n\n" }
	var s peerProgress
	if s.events("r", strings.NewReader(fixture(update))) != nil || s.fragments["i"] != "答复" || s.state != "completed" {
		t.Fatal(s)
	}
	for _, invalid := range []string{
		strings.Replace(update, `"t"`, `"u"`, 1),
		strings.Replace(update, `"c"`, `"d"`, 1),
		strings.Replace(update, `"r"`, `"e"`, 1),
		strings.Replace(update, `"text"`, `"file"`, 1),
		"null", strings.Repeat("a", 1<<20),
	} {
		var p peerProgress
		if p.events("r", strings.NewReader(fixture(invalid))) == nil {
			t.Fatal("accepted malformed peer event")
		}
	}
}
