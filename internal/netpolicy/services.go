package netpolicy

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"time"
)

// Service clients can be created at package initialization, before the
// platform has validated its deployment configuration. Default to private.
var publicServices atomic.Bool

// EnablePublicServices is called once by the production platform at startup.
// The desktop backend, update client, store and Rill do not opt in.
func EnablePublicServices() { publicServices.Store(true) }

var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

// PublicAddress accepts ordinary public addresses, excluding
// link-local metadata, multicast, unspecified and special-use ranges.
func PublicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if Allowed(ip) {
		return false
	}
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, p := range special {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// ServiceAddress applies the deployment switch to a TLS service destination.
func ServiceAddress(ip netip.Addr) bool {
	return Allowed(ip) || publicServices.Load() && PublicAddress(ip)
}

// DialServiceTLS is for clients that verify the peer certificate immediately
// after connecting. Plain TCP clients must continue to use DialContext.
func DialServiceTLS(ctx context.Context, network, address string) (net.Conn, error) {
	return dial(ctx, network, address, ServiceAddress)
}

type splitTransport struct {
	plain, secure *http.Transport
}

func (t splitTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		return t.secure.RoundTrip(r)
	}
	return t.plain.RoundTrip(r)
}

func (t splitTransport) CloseIdleConnections() {
	t.plain.CloseIdleConnections()
	t.secure.CloseIdleConnections()
}

func tlsClient(timeout time.Duration, allowed func(netip.Addr) bool) *http.Client {
	c := Client(timeout)
	plain := c.Transport.(*http.Transport)
	secure := plain.Clone()
	secure.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return dial(ctx, network, address, allowed)
	}
	c.Transport = splitTransport{plain, secure}
	return c
}

// ServiceClient allows public HTTPS only in an opted-in platform process.
func ServiceClient(timeout time.Duration) *http.Client { return tlsClient(timeout, ServiceAddress) }

// PlatformClient probes the user-selected HTTPS platform without credentials.
func PlatformClient(timeout time.Duration) *http.Client { return tlsClient(timeout, PublicAddress) }
