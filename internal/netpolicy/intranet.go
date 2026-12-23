// Package netpolicy centralizes outbound runtime connections. It does not
// replace network segmentation and the installation's outbound firewall.
package netpolicy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"
)

var ErrAddress = errors.New("destination blocked by network policy")

func Allowed(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsValid() && addr.Zone() == "" && (addr.IsLoopback() || addr.IsPrivate())
}

// DialContext checks every resolved address and dials the numeric address
// directly, leaving the original host intact for TLS certificate checks.
func DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return dial(ctx, network, address, Allowed)
}

func dial(ctx context.Context, network, address string, allowed func(netip.Addr) bool) (net.Conn, error) {
	switch network {
	case "tcp", "tcp4", "tcp6":
	default:
		return nil, ErrAddress
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" {
		return nil, ErrAddress
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil || len(ips) == 0 {
		return nil, ErrAddress
	}
	dial := net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}
	var last error = ErrAddress
	for _, ip := range ips {
		if !allowed(ip) {
			continue
		}
		c, e := dial.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if e == nil {
			return c, nil
		}
		last = e
	}
	return nil, last
}

func Client(timeout time.Duration) *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy: nil, DialContext: DialContext, MaxConnsPerHost: 32, MaxIdleConnsPerHost: 16, IdleConnTimeout: time.Minute, TLSHandshakeTimeout: 6 * time.Second, MaxResponseHeaderBytes: 65536,
	}, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
