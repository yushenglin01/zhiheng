package delegation

import (
	"crypto/ed25519"
	"testing"
	"time"
)

func TestAssertionScope(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	now := time.Now().Truncate(time.Second)
	args := map[string]any{"user": "one", "region": "east", "count": 2}
	hash, _ := Digest(args)
	s := Subject{1, 7, 0, 3, 4, "one", "east", "department", "lookup", hash}
	raw, e := Issue(priv, "tickets", s, now)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []struct {
		aud   string
		space int64
		at    time.Time
	}{{"other", 0, now}, {"tickets", 3, now}, {"tickets", 0, now.Add(Lifetime)}, {"tickets", 0, now.Add(-time.Second)}} {
		if _, e := Verify(pub, raw, v.aud, v.space, v.at); e == nil {
			t.Fatal("accepted stale or wrong audience")
		}
	}
	c, e := Verify(pub, raw, "tickets", 0, now.Add(time.Second))
	if e != nil || !c.Matches("lookup", "one", "east", args) || c.Matches("lookup", "two", "east", args) || c.Matches("lookup", "one", "west", args) {
		t.Fatal(e)
	}
	args["count"] = 3
	if c.Matches("lookup", "one", "east", args) {
		t.Fatal("different inputs")
	}
}
