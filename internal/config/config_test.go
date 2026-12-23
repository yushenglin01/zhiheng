package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	for _, k := range []string{"SECRET_FILE", "ADMIN_PASSWORD_FILE", "DB_PASSWORD_FILE", "SERVICES_FILE", "PRIVATE_URL", "RUNTIME_URL", "DATABASE_URL", "NETWORK_MODE"} {
		t.Setenv("ZH_"+k, "")
	}
	t.Setenv("ZH_ADMIN_PASSWORD", strings.Repeat("x", 18))
	t.Setenv("ZH_SECRET", strings.Repeat("y", 60))
	t.Setenv("ZH_DB_PASSWORD", strings.Repeat("z", 24))
	for _, c := range []struct {
		mode, origin string
		ok           bool
	}{
		{"production", "http://127.0.0.1:8080", true}, {"demo", "http://127.0.0.1", true},
		{"production", "http://reports.company", false}, {"production", "https://reports.company", true},
		{"demo", "https://reports.company", false}, {"test", "https://reports.company", false},
		{"production", "https://x:y@reports.company", false}, {"production", "https://reports.company/path", false},
	} {
		t.Setenv("ZH_MODE", c.mode)
		t.Setenv("ZH_PUBLIC_URL", c.origin)
		if _, err := Load(); (err == nil) != c.ok {
			t.Error(c, err)
		}
	}
	for _, tc := range []struct {
		network, mode, origin string
		valid                 bool
	}{
		{"", "production", "http://localhost:8710", true},
		{"intranet", "demo", "http://localhost:8725", true},
		{"intranet", "production", "https://reports.internal", true},
		{"public", "production", "https://reports.example.com", true},
		{"public", "production", "https://reports.example.com:8443", true},
		{"public", "production", "https://8.8.8.8", true},
		{"public", "production", "https://8.8.8.8:8443", true},
		{"public", "production", "https://[2606:4700:4700::1111]", true},
		{"public", "production", "http://8.8.8.8", false},
		{"public", "production", "https://[8.8.8.8]", false},
		{"public", "production", "https://10.0.0.45", false},
		{"public", "production", "https://169.254.169.254", false},
		{"public", "production", "https://[::ffff:8.8.8.8]", false},
		{"public", "demo", "https://8.8.8.8", false},
		{"public", "production", "http://localhost:8710", false},
		{"public", "production", "https://localhost", false},
		{"public", "production", "https://127.0.0.1", false},
		{"public", "production", "https://*.example.com", false},
		{"public", "demo", "https://localhost", false},
		{"public", "demo", "https://reports.example.com", false},
		{"unknown", "production", "https://reports.example.com", false},
	} {
		t.Setenv("ZH_NETWORK_MODE", tc.network)
		t.Setenv("ZH_MODE", tc.mode)
		t.Setenv("ZH_PUBLIC_URL", tc.origin)
		c, err := Load()
		if (err == nil) != tc.valid || err == nil && c.PublicNetwork != (tc.network == "public") {
			t.Errorf("network config %+v: %v", tc, err)
		}
	}
	t.Setenv("ZH_NETWORK_MODE", "")
	t.Setenv("ZH_PUBLIC_URL", "https://reports.internal")
	f := filepath.Join(t.TempDir(), "services.json")
	t.Setenv("ZH_SERVICES_FILE", f)
	for _, x := range []string{`{"other":1}`, `{"model":{"endpoint":"http://server"}}`, `{"knowledge":{"scopes":{"*":{"key":"key","bases":["x"]}}}}`, `{}{}`} {
		if err := os.WriteFile(f, []byte(x), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Error("invalid config accepted", x)
		}
	}
}
