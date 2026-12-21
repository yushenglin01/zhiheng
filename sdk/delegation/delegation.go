// Package delegation verifies per-call identity assertions for a private MCP server.
// Verify the exact arguments locally, then consume the assertion online before
// returning any data. A verifier must still enforce its own row-level permissions.
package delegation

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const MetaKey = "zhiheng.internal/delegation"
const issuer = "zhiheng-mcp"
const Lifetime = 45 * time.Second

var ErrInvalid = errors.New("invalid delegated identity")

type Subject struct {
	UserID     int64  `json:"userId"`
	Revision   int64  `json:"revision"`
	SpaceID    int64  `json:"spaceId"`
	AgentID    int64  `json:"agentId"`
	RunID      int64  `json:"runId"`
	Login      string `json:"login"`
	Department string `json:"department"`
	Scope      string `json:"scope"`
	Tool       string `json:"tool"`
	Binding    string `json:"binding"`
}
type Claims struct {
	Subject
	jwt.RegisteredClaims
}

func Digest(arguments map[string]any) (string, error) {
	raw, e := json.Marshal(arguments)
	if e != nil || len(raw) > 128<<10 || arguments == nil {
		return "", ErrInvalid
	}
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
func (s Subject) valid() bool {
	return s.UserID > 0 && s.Revision > 0 && s.RunID > 0 && s.SpaceID >= 0 && s.AgentID > 0 && s.Login != "" && s.Department != "" && (s.Scope == "self" || s.Scope == "department") && s.Tool != "" && len(s.Binding) == 43
}
func Issue(key ed25519.PrivateKey, audience string, s Subject, at time.Time) (string, error) {
	if len(key) != ed25519.PrivateKeySize || audience == "" || !s.valid() {
		return "", ErrInvalid
	}
	var nonce [24]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return "", e
	}
	v := Claims{s, jwt.RegisteredClaims{ID: base64.RawURLEncoding.EncodeToString(nonce[:]), Issuer: issuer, Subject: strconv.FormatInt(s.UserID, 10), Audience: jwt.ClaimStrings{audience}, IssuedAt: jwt.NewNumericDate(at), NotBefore: jwt.NewNumericDate(at), ExpiresAt: jwt.NewNumericDate(at.Add(Lifetime))}}
	return jwt.NewWithClaims(jwt.SigningMethodEdDSA, v).SignedString(key)
}
func Verify(key ed25519.PublicKey, raw, audience string, spaceID int64, at time.Time) (Claims, error) {
	var c Claims
	if len(key) != ed25519.PublicKeySize || len(raw) > 4096 || audience == "" {
		return c, ErrInvalid
	}
	tok, e := jwt.ParseWithClaims(raw, &c, func(*jwt.Token) (any, error) { return key, nil }, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(issuer), jwt.WithAudience(audience), jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithTimeFunc(func() time.Time { return at }), jwt.WithStrictDecoding())
	if e != nil || !tok.Valid || !c.Subject.valid() || len(c.Audience) != 1 || c.SpaceID != spaceID || c.RegisteredClaims.Subject != strconv.FormatInt(c.UserID, 10) || c.IssuedAt == nil || c.NotBefore == nil || c.ExpiresAt == nil || c.ExpiresAt.Sub(c.IssuedAt.Time) != Lifetime || !c.NotBefore.Equal(c.IssuedAt.Time) || len(c.ID) != 32 {
		return Claims{}, ErrInvalid
	}
	return c, nil
}
func (c Claims) Matches(tool, login, department string, args map[string]any) bool {
	d, e := Digest(args)
	return e == nil && d == c.Binding && c.Tool == tool && c.Login == login && c.Department == department
}
