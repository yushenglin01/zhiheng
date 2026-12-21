package agent

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zhiheng/internal/config"
)

func TestProbeNeverGenerates(t *testing.T) {
	for _, tc := range []struct {
		code  int
		state string
	}{{405, "reachable"}, {500, "down"}, {401, "down"}, {429, "cooldown"}, {302, "down"}, {404, "down"}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "HEAD" || r.URL.Path != "/v1/chat/completions" || r.ContentLength != 0 || r.Header.Get("Authorization") != "Bearer internal-key" {
				t.Errorf("unexpected probe %s %s", r.Method, r.URL.Path)
			}
			w.WriteHeader(tc.code)
		}))
		v := ProbeModel(context.Background(), config.ModelService{Endpoint: server.URL + "/v1", Key: "internal-key", Name: "qa"})
		server.Close()
		if v.State != tc.state || strings.Contains(v.Detail, "internal-key") {
			t.Fatalf("%d %v", tc.code, v)
		}
	}
	e := &url.Error{Op: "Head", URL: "https://secret-host", Err: x509.UnknownAuthorityError{}}
	if x := connectionFailure(e); !strings.Contains(x.Detail, "证书") || strings.Contains(x.Detail, "secret") {
		t.Fatal(x)
	}
	if x := connectionFailure(errors.New("sensitive")); strings.Contains(x.Detail, "sensitive") {
		t.Fatal(x)
	}
}
