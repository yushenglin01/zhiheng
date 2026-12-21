package config

import (
	"errors"
	"slices"
	"strings"
)

type MemoryBackend struct {
	Endpoint string `json:"endpoint"`
	Key      string `json:"key"`
}
type Embedding struct {
	Endpoint string `json:"endpoint"`
	Name     string `json:"name"`
	Key      string `json:"key,omitempty"`
}

func (s Services) checkCatalog() error {
	bad := errors.New("invalid intranet service catalog")
	for alias, p := range s.MemoryBackends {
		if !providerAlias.MatchString(alias) || !approvedEndpoint(p.Endpoint) || !strings.HasPrefix(p.Endpoint, "https://") || len(p.Key) < 24 || strings.ContainsAny(p.Key, "\r\n\x00") {
			return bad
		}
	}
	for alias, p := range s.Embeddings {
		if !providerAlias.MatchString(alias) || !approvedEndpoint(p.Endpoint) || strings.TrimSpace(p.Name) == "" || len(p.Name) > 240 || strings.ContainsAny(p.Name+p.Key, "\r\n\x00") {
			return bad
		}
	}
	for alias, set := range s.ToolCredentials {
		t, ok := s.MCP[alias]
		if !ok || t.Extension != nil || t.Transport == "stdio" || len(set) > 64 {
			return bad
		}
		for name, secret := range set {
			if !providerAlias.MatchString(name) || strings.TrimSpace(secret) != secret || len(secret) < 24 || len(secret) > 4096 || strings.ContainsAny(secret, "\x00\r\n") || secret == t.DelegationSeed {
				return bad
			}
		}
	}
	for k, variants := range s.RuntimeVersions {
		base, ok := s.Extensions[k]
		if !ok || len(variants) > 24 {
			return bad
		}
		seen := map[string]bool{base.Version: true}
		for _, ext := range variants {
			if seen[ext.Version] || !ext.valid() || ext.Protocol != base.Protocol || ext.MinRole != base.MinRole || !slices.Equal(ext.Departments, base.Departments) || ext.WriteFiles && !base.WriteFiles || ext.ReadFiles && !base.ReadFiles {
				return bad
			}
			if e := (&Services{Extensions: map[string]Extension{k: ext}}).mountExtensions(); e != nil {
				return bad
			}
			seen[ext.Version] = true
		}
	}
	seen := map[string]bool{}
	for _, ref := range s.Staged {
		kind, alias, ok := strings.Cut(ref, "/")
		if !ok || seen[ref] {
			return bad
		}
		seen[ref] = true
		switch kind {
		case "model":
			if _, ok := s.Provider(alias); !ok || alias == "local" {
				return bad
			}
		case "mcp":
			if s.MCP[alias].Extension != nil || len(s.MCP[alias].Tools) == 0 {
				return bad
			}
		case "extension":
			if _, ok := s.Extensions[alias]; !ok {
				return bad
			}
		default:
			return bad
		}
	}
	return nil
}
