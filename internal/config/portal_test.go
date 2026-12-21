package config

import (
	"testing"
	"zhiheng/internal/netpolicy"
)

func TestPortalOrigin(t *testing.T) {
	for _, s := range []string{"https://ops.corp", "https://10.0.0.15:8443", "https://[fd00::1]", "https://portal"} {
		if !netpolicy.Origin(s, false) {
			t.Errorf("rejected %s", s)
		}
	}
	if !netpolicy.Origin("http://127.0.0.1:8729", true) {
		t.Fatal("loopback demo")
	}
	for _, s := range []string{"", "*", "https://*.corp", "https://x.corp;", "https://a.corp https://b.corp", "https://x:0", "https://x:0001", "https://x:443", "http://127.0.0.1:8080", "http://corp", "https://evil@portal", "https://a/x", "https://x?", "https://x#", "https://8.8.8.8", "https://0x7f000001", "https://99999", "https://z\r\nb:80", "https://corp.", "https://x/../"} {
		if netpolicy.Origin(s, false) {
			t.Errorf("accepted %s", s)
		}
	}
	c := Config{PublicURL: "https://platform:443", Services: Services{Portals: map[string]Portal{"ops": {Name: "same", Origin: "https://platform"}}}}
	if c.validatePortals() == nil {
		t.Fatal("same origin must be rejected")
	}
}
