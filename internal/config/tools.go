package config

import (
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strings"
)

type MCPDefinition struct {
	PeerSkill  string               `json:"peerSkill,omitempty"`
	PeerStream bool                 `json:"peerStream,omitempty"`
	Reusable   bool                 `json:"reusable,omitempty"`
	Input      string               `json:"input"`
	Login      string               `json:"login"`
	Department string               `json:"department"`
	ReadOnly   bool                 `json:"readOnly"`
	Params     map[string]ToolParam `json:"params,omitempty"`
	Keywords   []string             `json:"keywords,omitempty"`
}
type MCPService struct {
	CredentialVersion int64                    `json:"-"`
	Discovery         string                   `json:"-"`
	DelegationSeed    string                   `json:"delegationSeed,omitempty"`
	Extension         *Extension               `json:"-"`
	Transport         string                   `json:"transport,omitempty"`
	PostPath          string                   `json:"postPath,omitempty"`
	Module            string                   `json:"module,omitempty"`
	Digest            string                   `json:"digest,omitempty"`
	Timeout           int                      `json:"timeout,omitempty"`
	Endpoint          string                   `json:"endpoint"`
	Key               string                   `json:"key"`
	Tools             map[string]MCPDefinition `json:"tools"`
}

var mcpName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,95}$`)

func (s Services) validateTools() error {
	for key, v := range s.MCP {
		if v.DelegationSeed != "" {
			seed, e := base64.StdEncoding.Strict().DecodeString(v.DelegationSeed)
			if e != nil || len(seed) != 32 || base64.StdEncoding.EncodeToString(seed) != v.DelegationSeed || !strings.HasPrefix(v.Endpoint, "https://") || len(v.Key) < 24 || v.Key == v.DelegationSeed || v.Transport == "stdio" || v.Extension != nil {
				return errors.New("invalid MCP delegation configuration")
			}
		}
		if !providerAlias.MatchString(key) || !slices.Contains([]string{"", "streamable_http", "stdio", "sse", "a2a"}, v.Transport) || v.Timeout < 0 || v.Timeout > 45 || !v.validTransport() || len(v.Tools) < 1 || len(v.Tools) > 100 || strings.ContainsAny(v.Key, "\n\r\x00") {
			return errors.New("invalid MCP service")
		}
		for name, t := range v.Tools {
			if v.Transport == "a2a" {
				if !regexp.MustCompile("^[a-zA-Z0-9_.:-]{1,128}$").MatchString(t.PeerSkill) || len(t.Params) != 0 || t.Reusable || v.DelegationSeed != "" || len(v.Key) < 24 || len(v.Key) > 4096 || strings.TrimSpace(v.Key) != v.Key || v.PostPath != "" || v.Extension != nil || !t.ReadOnly || t.Login != "" || t.Department != "" || t.Input != "" || !mcpName.MatchString(name) {
					return errors.New("invalid private A2A peer")
				}
				if !t.validParams() {
					return errors.New("invalid A2A keywords")
				}
				continue
			}
			if t.PeerSkill != "" || t.PeerStream {
				return errors.New("peer settings require A2A transport")
			}
			if !t.validParams() || !mcpName.MatchString(name) || !t.ReadOnly || !mcpName.MatchString(t.Input) || !mcpName.MatchString(t.Login) || !mcpName.MatchString(t.Department) || t.Input == t.Login || t.Input == t.Department || t.Login == t.Department {
				return errors.New("invalid read-only MCP tool or identity mapping")
			}
		}
	}
	return nil
}
