package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"zhiheng/internal/config"
)

// Use a local HTTPS identity provider, with real PKCE, token verification,
// and signing-key retrieval. No enterprise credentials or network are needed.
func TestSingleSignOn(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const client, secret, platform = "test-client", "test-secret", "https://platform.test"
	var mu sync.Mutex
	var issued url.Values
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/jwks":
			n := base64.RawURLEncoding.EncodeToString(key.N.Bytes())
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "kid": "one", "n": n, "e": "AQAB", "use": "sig"}}})
		case "/token":
			mu.Lock()
			q := issued
			mu.Unlock()
			id, password, ok := r.BasicAuth()
			if !ok || id != client || password != secret || r.Method != "POST" || r.FormValue("grant_type") != "authorization_code" || r.FormValue("redirect_uri") != platform+"/api/sso/callback" || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != q.Get("code_challenge") {
				t.Error("unexpected token exchange parameters")
				w.WriteHeader(400)
				return
			}
			now := time.Now()
			c := jwt.MapClaims{"iss": "https://" + r.Host, "aud": client, "sub": "enterprise-user-42", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "nonce": q.Get("nonce")}
			switch r.FormValue("code") {
			case "nonce":
				c["nonce"] = "invalid"
			case "issuer":
				c["iss"] = platform
			case "audience":
				c["aud"] = "other"
			case "party":
				c["azp"] = "other"
			case "multiple":
				c["aud"] = []string{client, "other"}
			case "expired":
				c["exp"] = now.Add(-time.Minute).Unix()
			case "subject":
				c["sub"] = " "
			case "stale":
				c["iat"] = now.Add(-time.Hour).Unix()
			case "future":
				c["iat"] = now.Add(time.Hour).Unix()
			case "ok":
				c["azp"] = client
			default:
				w.WriteHeader(400)
				return
			}
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
			token.Header["kid"] = "one"
			signed, e := token.SignedString(key)
			if e != nil {
				t.Error(e)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "fixture", "token_type": "Bearer", "id_token": signed})
		default:
			http.NotFound(w, r)
		}
	}))
	defer issuer.Close()
	c := config.OIDC{Issuer: issuer.URL, ClientID: client, ClientSecret: secret, AuthorizationURL: issuer.URL + "/authorize", TokenURL: issuer.URL + "/token", JWKSURL: issuer.URL + "/jwks"}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	o := newSSO(c, platform, issuer.Client())
	ctx := context.Background()
	start := func() (string, string) {
		t.Helper()
		raw, binding, e := o.Authorize(ctx)
		if e != nil {
			t.Fatal(e)
		}
		u, e := url.Parse(raw)
		if e != nil {
			t.Fatal(e)
		}
		q := u.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("scope") != "openid" || q.Get("redirect_uri") != platform+"/api/sso/callback" || strings.Contains(raw, secret) {
			t.Fatal("incorrect authorization parameters")
		}
		mu.Lock()
		issued = q
		mu.Unlock()
		return q.Get("state"), binding
	}
	state, binding := start()
	if _, e := o.Complete(ctx, state, strings.Repeat("X", 64), "ok"); e == nil {
		t.Fatal("wrong browser binding")
	}
	if sub, e := o.Complete(ctx, state, binding, "ok"); e != nil || sub != "enterprise-user-42" {
		t.Fatal("valid sign-in failed", e)
	}
	if _, e := o.Complete(ctx, state, binding, "ok"); e == nil {
		t.Fatal("replayed callback")
	}
	for _, code := range []string{"nonce", "issuer", "party", "multiple", "audience", "expired", "stale", "subject", "future", "invalid"} {
		state, binding = start()
		if _, e := o.Complete(ctx, state, binding, code); e == nil {
			t.Errorf("accepted bad %s", code)
		}
	}
	state, binding = start()
	f := o.flows[state]
	f.expires = time.Now().Add(-time.Minute)
	o.flows[state] = f
	if _, e := o.Complete(ctx, state, binding, "ok"); e == nil {
		t.Error("expired flow")
	}
	c.TokenURL = "https://elsewhere.test/login"
	if c.Validate() == nil {
		t.Fatal("unexpected cross-origin token delivery")
	}
	c.AuthorizationURL = "https://203.0.113.7/authorize"
	if _, _, e := NewSSO(c, platform).Authorize(ctx); e == nil {
		t.Fatal("allowed external endpoint")
	}
}
