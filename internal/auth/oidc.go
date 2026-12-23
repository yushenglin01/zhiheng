package auth

import (
	"context"
	"crypto/hmac"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
	"zhiheng/internal/store"
)

type exchange struct {
	state, binding, nonce, verifier, linkSession string
	expires                                      time.Time
}
type SSO struct {
	mu       sync.Mutex
	flows    map[string]exchange
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	http     *http.Client
	issuer   string
	selfLink bool
}

func NewSSO(c config.OIDC, base string) *SSO {
	if c.Issuer == "" {
		return nil
	}
	return newSSO(c, base, netpolicy.ServiceClient(12*time.Second))
}
func newSSO(c config.OIDC, base string, client *http.Client) *SSO {
	ctx := oidc.ClientContext(context.Background(), client)
	keys := oidc.NewRemoteKeySet(ctx, c.JWKSURL)
	redirect := base + "/api/sso/callback"
	if c.Code != "" && c.Code != "default" {
		redirect += "/" + c.Code
	}
	return &SSO{issuer: c.Issuer, selfLink: c.SelfLink, http: client, flows: map[string]exchange{},
		oauth: oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: redirect, Scopes: []string{oidc.ScopeOpenID},
			Endpoint: oauth2.Endpoint{AuthURL: c.AuthorizationURL, TokenURL: c.TokenURL, AuthStyle: oauth2.AuthStyleInHeader}},
		verifier: oidc.NewVerifier(c.Issuer, keys, &oidc.Config{ClientID: c.ClientID, SupportedSigningAlgs: []string{oidc.RS256}})}
}

// Authorize creates a linked, single-use state and browser binding.
// Only a short-lived random binding is placed on the user's device.
func (o *SSO) Authorize(ctx context.Context) (string, string, error) {
	return o.Start(ctx, "")
}
func (o *SSO) Start(ctx context.Context, linkSession string) (string, string, error) {
	if linkSession != "" && !o.selfLink {
		return "", "", core.Denied
	}
	u, e := url.Parse(o.oauth.Endpoint.AuthURL)
	if e != nil {
		return "", "", core.Denied
	}
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if e != nil || len(ips) == 0 {
		return "", "", core.Fail(503, "无法连接身份服务")
	}
	for _, ip := range ips {
		if !netpolicy.ServiceAddress(ip) {
			return "", "", core.Denied
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	for k, f := range o.flows {
		if !f.expires.After(now) {
			delete(o.flows, k)
		}
	}
	if len(o.flows) >= 2048 {
		return "", "", core.Fail(429, "登录请求过多")
	}
	f := exchange{linkSession: linkSession, state: config.Random(24), nonce: config.Random(24), binding: config.Random(32), verifier: oauth2.GenerateVerifier(), expires: now.Add(5 * time.Minute)}
	o.flows[f.state] = f
	return o.oauth.AuthCodeURL(f.state, oidc.Nonce(f.nonce), oauth2.S256ChallengeOption(f.verifier)), f.binding, nil
}
func (o *SSO) Complete(ctx context.Context, state, binding, code string) (string, error) {
	subject, link, err := o.Finish(ctx, state, binding, code)
	if link != "" {
		return "", core.Denied
	}
	return subject, err
}
func (o *SSO) Finish(ctx context.Context, state, binding, code string) (string, string, error) {
	if len(code) > 4096 || code == "" || len(state) != 48 || len(binding) != 64 {
		return "", "", core.Denied
	}
	o.mu.Lock()
	f, ok := o.flows[state]
	if ok && hmac.Equal([]byte(binding), []byte(f.binding)) {
		delete(o.flows, state)
	} else {
		ok = false
	}
	o.mu.Unlock()
	if !ok || !f.expires.After(time.Now()) {
		return "", "", core.Denied
	}
	ctx = oidc.ClientContext(ctx, o.http)
	tok, e := o.oauth.Exchange(ctx, code, oauth2.VerifierOption(f.verifier))
	if e != nil {
		return "", "", core.Denied
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" || len(raw) > 65536 {
		return "", "", core.Denied
	}
	id, e := o.verifier.Verify(ctx, raw)
	if e != nil || id.Issuer != o.issuer || id.IssuedAt.IsZero() || time.Since(id.IssuedAt) > 10*time.Minute || time.Until(id.IssuedAt) > time.Minute || !core.Text(id.Subject, 255) || !hmac.Equal([]byte(id.Nonce), []byte(f.nonce)) {
		return "", "", core.Denied
	}
	var claims struct {
		Party string `json:"azp"`
	}
	if id.Claims(&claims) != nil || (len(id.Audience) > 1 || claims.Party != "") && claims.Party != o.oauth.ClientID {
		return "", "", core.Denied
	}
	return id.Subject, f.linkSession, nil
}

// An existing account must be linked to this exact issuer and subject.
// Disabling selfLink also disables every self-service login for that source.
func (o *SSO) Login(db *gorm.DB, subject, rid, old string) (string, error) {
	var raw string
	e := db.Transaction(func(tx *gorm.DB) error {
		var u store.User
		e := tx.Select("users.*").Joins("JOIN oidc_identities f ON f.user_id=users.id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("f.issuer=? AND f.subject=? AND users.active AND NOT users.must_change AND ((f.managed AND users.sso_issuer=f.issuer AND users.sso_subject=f.subject) OR (NOT f.managed AND ? AND users.sso_issuer=''))", o.issuer, subject, o.selfLink).First(&u).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return core.Denied
		}
		if e != nil {
			return e
		}
		u.Issuer = o.issuer
		raw, e = openSession(tx, u.Actor, old)
		if e != nil {
			return e
		}
		return store.Audit(tx, u.Actor, "sso.login", "企业身份", "success", rid)
	})
	return raw, e
}
