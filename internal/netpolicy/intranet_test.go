package netpolicy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestOnlyIntranet(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.0.0.7", "172.16.0.1", "172.31.255.254", "192.168.10.2", "::1", "fd00::abc", "::ffff:10.2.3.4"} {
		if !Allowed(netip.MustParseAddr(s)) {
			t.Error("denied", s)
		}
	}
	for _, s := range []string{"0.0.0.0", "::", "172.32.0.1", "192.0.2.1", "169.254.169.254", "fe80::1", "2001:db8::1", "::ffff:203.0.113.55", "224.0.0.1"} {
		if Allowed(netip.MustParseAddr(s)) {
			t.Error("allowed", s)
		}
	}
	if _, e := DialContext(context.Background(), "unix", "/tmp/socket"); !errors.Is(e, ErrAddress) {
		t.Fatal(e)
	}
}
func TestNoRedirectOrProxy(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://invalid.invalid:9090")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/blocked", http.StatusFound) }))
	defer s.Close()
	c := Client(2 * time.Second)
	if c.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("proxy enabled")
	}
	resp, e := c.Get(s.URL)
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 302 {
		t.Fatal(resp.StatusCode)
	}
}
