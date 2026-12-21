package config

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ssoCode = regexp.MustCompile("^[a-z][a-z0-9_-]{0,30}$")

func (s Services) IdentitySources() []OIDC {
	out := []OIDC{}
	if s.OIDC.Issuer != "" {
		v := s.OIDC
		v.Code = "default"
		if v.Name == "" {
			v.Name = "企业身份"
		}
		out = append(out, v)
	}
	return append(out, s.OIDCProviders...)
}
func (s Services) checkIdentities(secure, demo bool) error {
	if e := s.OIDC.Validate(); e != nil {
		return e
	}
	if s.OIDC.Code != "" && s.OIDC.Code != "default" {
		return errors.New("legacy oidc code must be default")
	}
	list := s.IdentitySources()
	if len(list) > 8 {
		return errors.New("at most 8 identity sources")
	}
	if len(list) > 0 && (!secure || demo) {
		return errors.New("OIDC requires a production HTTPS origin")
	}
	seen, issuers, names := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, v := range list {
		if err := v.Validate(); err != nil {
			return err
		}
		if v.Issuer == "" || v.Code == "default" && (s.OIDC.Issuer == "" || i != 0) || !ssoCode.MatchString(v.Code) || seen[v.Code] || issuers[v.Issuer] || names[v.Name] || strings.TrimSpace(v.Name) == "" || v.Name != strings.TrimSpace(v.Name) || utf8.RuneCountInString(v.Name) > 40 || strings.IndexFunc(v.Name, unicode.IsControl) >= 0 {
			return errors.New("identity sources require distinct codes, names and issuers")
		}
		seen[v.Code] = true
		issuers[v.Issuer] = true
		names[v.Name] = true
	}
	return nil
}
