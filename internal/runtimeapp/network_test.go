package runtimeapp

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"zhiheng/internal/config"
)

func TestNetworkHandler(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		public                             bool
		peer, forwarded, proto, host, path string
		want                               int
	}{
		{"intranet", false, "10.1.1.8:1234", "", "", "intra", "/", 204},
		{"intranet proxy", false, "172.20.0.1:1234", "192.168.1.2", "https", "intra", "/", 204},
		{"public ingress disabled", false, "172.20.0.1:1234", "8.8.8.8", "https", "app.test", "/api/info", 403},
		{"external peer cannot forge headers", false, "8.8.8.8:1234", "10.0.0.1", "https", "app.test", "/", 403},
		{"public ingress enabled", true, "172.20.0.1:1234", "8.8.8.8", "https", "app.test", "/api/info", 204},
		{"public workspace", true, "172.20.0.1:1234", "8.8.8.8", "https", "app.test", "/api/w/1/me", 204},
		{"wrong host", true, "172.20.0.1:1234", "8.8.8.8", "https", "other.test", "/", 421},
		{"no proxy", true, "8.8.8.8:1234", "8.8.8.8", "https", "app.test", "/", 403},
		{"plaintext", true, "172.20.0.1:1234", "8.8.8.8", "http", "app.test", "/", 403},
		{"missing address", true, "172.20.0.1:1234", "", "https", "app.test", "/", 403},
		{"ambiguous address", true, "172.20.0.1:1234", "8.8.8.8, 10.0.0.1", "https", "app.test", "/", 403},
		{"worker local", true, "172.20.0.1:1234", "", "", "127.0.0.1", "/api/tool-worker/claim", 204},
		{"worker proxied", true, "172.20.0.1:1234", "8.8.8.8", "https", "app.test", "/api/tool-worker/claim", 404},
		{"health", true, "127.0.0.1:1234", "", "", "127.0.0.1:8080", "/readyz", 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{PublicNetwork: tc.public, PublicURL: "https://app.test"}
			handler := networkHandler(cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.public && tc.forwarded != "" && r.RemoteAddr != "8.8.8.8:1234" {
					t.Errorf("unexpected rate limit address %s", r.RemoteAddr)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			r := httptest.NewRequest(http.MethodGet, tc.path, nil)
			r.Host, r.RemoteAddr = tc.host, tc.peer
			if tc.forwarded != "" {
				r.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}
