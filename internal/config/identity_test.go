package config

import "testing"

func TestIdentitySources(t *testing.T) {
	old := OIDC{Issuer: "https://auth.local", AuthorizationURL: "https://auth.local/auth", TokenURL: "https://auth.local/token", JWKSURL: "https://auth.local/jwks", ClientID: "qa", ClientSecret: "fixture"}
	s := Services{OIDC: old}
	if s.checkIdentities(true, false) != nil || s.IdentitySources()[0].Code != "default" {
		t.Fatal("legacy config")
	}
	other := old
	other.Code = "staff"
	other.Name = "员工"
	other.Issuer += "/staff"
	s.OIDCProviders = []OIDC{other}
	if s.checkIdentities(true, false) != nil || s.checkIdentities(false, false) == nil || s.checkIdentities(true, true) == nil {
		t.Fatal("https")
	}
	for _, k := range []string{"default", "", "staff/../login", "a?x", "a.b"} {
		s.OIDCProviders[0].Code = k
		if s.checkIdentities(true, false) == nil {
			t.Fatal(k)
		}
	}
	other.Issuer = old.Issuer
	s.OIDCProviders[0] = other
	if s.checkIdentities(true, false) == nil {
		t.Fatal("duplicate issuer")
	}
}
