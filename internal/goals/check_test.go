package goals

import "testing"

func TestSlot(t *testing.T) {
	c := Check{Kind: "json", Slot: "summary_1", Fields: []string{"a", "b"}}
	for _, s := range []string{`{"a":1}`, `{"a":1,"b":null}`, `{"a":0,"b":1,"b":3}`, `{"a":{"b":true}}`, `{"a":false,"b":0} {}`, `[]`, "not json"} {
		if ok, _ := c.Assess("PASS", []byte(s)); ok {
			t.Error(s)
		}
	}
	if ok, why := c.Assess("", []byte(`{"a":false,"b":0}`)); !ok {
		t.Fatal(why)
	}
	c.Fields = []string{"a", "a"}
	if c.Valid() == nil {
		t.Fatal("duplicate requirement")
	}
}
