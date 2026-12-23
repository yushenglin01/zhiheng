package netpolicy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestServiceNetworks(t *testing.T) {
	defer publicServices.Store(false)
	client := ServiceClient(time.Second)
	defer client.CloseIdleConnections()
	public := netip.MustParseAddr("8.8.8.8")
	if ServiceAddress(public) {
		t.Fatal("intranet default allowed public address")
	}
	EnablePublicServices()
	for _, raw := range []string{"8.8.8.8", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		ip := netip.MustParseAddr(raw)
		if !ServiceAddress(ip) || !PublicAddress(ip) || Allowed(ip) {
			t.Error("incorrect public destination policy", raw)
		}
	}
	for _, raw := range []string{"0.0.0.0", "100.64.0.1", "169.254.169.254", "::ffff:169.254.169.254", "198.18.0.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "::", "fe80::1", "2001:db8::1", "fd00::1%eth0"} {
		if ServiceAddress(netip.MustParseAddr(raw)) {
			t.Error("allowed special address", raw)
		}
	}
	for _, raw := range []string{"127.0.0.1", "192.168.0.1", "fd00::1"} {
		ip := netip.MustParseAddr(raw)
		if !ServiceAddress(ip) || PublicAddress(ip) {
			t.Error("incorrect private destination policy", raw)
		}
	}
	// Exercise the transport selection without sending any network packets.
	tr := client.Transport.(splitTransport)
	sentinel := errors.New("selected TLS transport")
	tr.secure.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, sentinel
	}
	if _, e := client.Get("http://8.8.8.8/"); !errors.Is(e, ErrAddress) {
		t.Fatalf("plaintext request: %v", e)
	}
	if _, e := client.Get("https://service.example/"); !errors.Is(e, sentinel) {
		t.Fatalf("HTTPS request: %v", e)
	}
	if tr.secure.Proxy != nil || tr.plain.Proxy != nil || client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("redirect or proxy enabled")
	}
}
