package extensions

import (
	"context"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

const header = "0061736d0100000001070160027f7f017f030201000503010001071602066d656d6f72790200097472616e73666f726d0000"

func TestBoundedModule(t *testing.T) {
	run := func(body string, valid bool, input string) (string, error) {
		b, err := hex.DecodeString(header + body)
		if err != nil {
			t.Fatal(err)
		}
		digest := Digest(b)
		if !valid {
			digest = ""
		}
		return Transform(context.Background(), b, digest, input, false)
	}
	const identity = "0a0601040020010b"
	if v, e := run(identity, true, "测试 UTF8"); e != nil || v != "测试 UTF8" {
		t.Fatalf("bad round trip %s %v", v, e)
	}
	if _, e := run(identity, false, "hello"); e == nil {
		t.Fatal("unregistered")
	}
	if _, e := run(identity, true, strings.Repeat("x", 17000)); e == nil {
		t.Fatal("uncapped input")
	}
	if _, e := run("0a06010400417f0b", true, "x"); e == nil {
		t.Fatal("uncapped output")
	}
	start := time.Now()
	if _, e := run("0a0b01090003400c000b41000b", true, "x"); e == nil || time.Since(start) > 2*time.Second {
		t.Fatal("loop was not interrupted")
	}
}
