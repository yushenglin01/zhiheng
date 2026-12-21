package plugin

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestNoInvocationBeforeHandshake(t *testing.T) {
	info := Info{"check", "1", Protocol}
	req := `{"jsonrpc":"2.0","method":"plugin/run","id":2,"params":{"input":"go"}}`
	setup := `{"jsonrpc":"2.0","method":"initialize","id":1,"params":{"protocol":"zhiheng.plugin.v1"}}
`
	calls := 0
	fn := func(Request) (Result, error) { calls++; return Result{}, errors.New("sensitive internal error") }
	var out bytes.Buffer
	for _, invalid := range []string{req, strings.Replace(setup, "v1", "v0", 1) + req} {
		if Serve(strings.NewReader(invalid), &out, info, fn) == nil || calls != 0 {
			t.Error("invalid handshake accepted")
		}
	}
	if e := Serve(strings.NewReader(setup+req), &out, info, fn); e != nil || calls != 1 || strings.Contains(out.String(), "sensitive") || !strings.Contains(out.String(), "error") {
		t.Fatal(e)
	}
}
