package runtimeapp

import (
	"net/http"
	"net/netip"
	"strings"

	"zhiheng/internal/config"
	"zhiheng/internal/netpolicy"
)

// The container port is private in both modes. The host proxy overwrites
// X-Forwarded-For with a single client address, never a client-supplied chain.
func networkHandler(cfg config.Config, next http.Handler) http.Handler {
	host := strings.TrimPrefix(cfg.PublicURL, "https://")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !netpolicy.Allowed(peer.Addr()) {
			http.Error(w, "private listener", http.StatusForbidden)
			return
		}
		forwarded := r.Header.Values("X-Forwarded-For")
		// The separately authenticated host worker calls the loopback binding
		// directly. Never expose this route through the public proxy.
		if strings.HasPrefix(r.URL.Path, "/api/tool-worker/") {
			if len(forwarded) != 0 || r.Header.Get("X-Forwarded-Proto") != "" {
				http.NotFound(w, r)
				return
			}
		} else if !cfg.PublicNetwork {
			for _, chain := range append(forwarded, r.Header.Values("X-Real-IP")...) {
				for _, raw := range strings.Split(chain, ",") {
					ip, err := netip.ParseAddr(strings.TrimSpace(raw))
					if err != nil || !netpolicy.Allowed(ip) {
						http.Error(w, "intranet only", http.StatusForbidden)
						return
					}
				}
			}
		} else if !(peer.Addr().Unmap().IsLoopback() && r.Method == "GET" && (r.URL.Path == "/livez" || r.URL.Path == "/readyz")) {
			if !strings.EqualFold(r.Host, host) {
				http.Error(w, "unexpected host", http.StatusMisdirectedRequest)
				return
			}
			ip, err := netip.ParseAddr(r.Header.Get("X-Forwarded-For"))
			if len(forwarded) != 1 || err != nil || ip.Zone() != "" || len(r.Header.Values("X-Forwarded-Proto")) != 1 || r.Header.Get("X-Forwarded-Proto") != "https" {
				http.Error(w, "HTTPS proxy required", http.StatusForbidden)
				return
			}
			// Gin ignores forwarded headers. Keep its per-client rate limits
			// effective across all workspaces behind the single host proxy.
			r.RemoteAddr = netip.AddrPortFrom(ip.Unmap(), peer.Port()).String()
		}
		next.ServeHTTP(w, r)
	})
}
