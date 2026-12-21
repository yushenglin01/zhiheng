package config

import (
	"strings"
	"testing"
)

func TestScopedDestinations(t *testing.T) {
	h := Webhook{Endpoint: "https://notify.intranet/ingress", Key: "whsec_" + strings.Repeat("A", 43) + "=", Name: "测试内网"}
	s := Services{Hooks: map[string]Webhook{"internal": h}, Spaces: map[string]SpacePolicy{"2": {Hooks: []string{"internal"}}}}
	if s.validateHooks() != nil || s.checkSpaces() != nil || len(s.ForSpace(1).Hooks) != 0 || len(s.ForSpace(2).Hooks) != 1 {
		t.Fatal("invalid webhook scope")
	}
	for _, v := range []string{"http://notify.intranet", "https://me@internal", "https://internal?k=v", "https://internal/#token"} {
		h.Endpoint = v
		s.Hooks["internal"] = h
		if s.validateHooks() == nil {
			t.Error("invalid address accepted")
		}
	}
	h.Key = "whsec_bad"
	if _, e := h.Secret(); e == nil {
		t.Error("invalid key")
	}
}
