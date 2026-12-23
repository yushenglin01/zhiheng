package config

import (
	"errors"
	"regexp"
	"slices"
	"zhiheng/internal/core"
)

// Only an operator can register a process, digest and protocol. Web clients
// can select an alias but cannot replace the registered transport or runtime.
type Extension struct {
	Workspace   *ActionSpace `json:"workspace,omitempty"`
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Protocol    string       `json:"protocol"`
	Module      string       `json:"module,omitempty"`
	Socket      string       `json:"socket,omitempty"`
	Digest      string       `json:"digest"`
	Timeout     int          `json:"timeout,omitempty"`
	ReadFiles   bool         `json:"readFiles,omitempty"`
	WriteFiles  bool         `json:"writeFiles,omitempty"`
	Keywords    []string     `json:"keywords,omitempty"`
	Departments []string     `json:"departments,omitempty"`
	Hosts       []string     `json:"hosts,omitempty"`
	MinRole     string       `json:"minRole,omitempty"`
}

func (c Extension) Allows(u core.Actor) bool {
	return u.Active && !u.MustChange && (c.MinRole == "" || u.Allows(c.MinRole)) && (u.Admin() || len(c.Departments) == 0 || slices.Contains(c.Departments, u.Dept))
}

var moduleDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func (c Extension) valid() bool {
	if !core.Text(c.Name, 38) || !core.Text(c.Version, 28) || c.Timeout < 0 || c.Timeout > 45 || c.MinRole != "" && !core.Level(c.MinRole) {
		return false
	}
	if !c.validSpace() {
		return false
	}
	if c.IsAction() {
		if c.Socket != "" || c.Module != "" || c.Digest != "" || c.ReadFiles || c.WriteFiles || !c.validHosts() {
			return false
		}
	} else if !slices.Contains([]string{"acp", "plugin"}, c.Protocol) || !moduleDigest.MatchString(c.Digest) || len(c.Hosts) > 0 {
		return false
	} else if c.Socket != "" {
		if c.Module != "" || !providerAlias.MatchString(c.Socket) || c.Protocol != "acp" {
			return false
		}
	} else if !providerAlias.MatchString(c.Module) {
		return false
	}
	for _, d := range c.Departments {
		if !core.Text(d, 48) {
			return false
		}
	}
	return true
}

// Bridge only the invocation metadata into the existing approval and queue
// model. No ACP traffic is sent using the MCP transport.
func (s *Services) MountApproved() error { return s.mountExtensions() }
func (s *Services) mountExtensions() error {
	if s.ToolWorker != (ToolWorker{}) && !moduleDigest.MatchString(s.ToolWorker.Key) {
		return errors.New("invalid worker key")
	}
	if len(s.Extensions) > 32 {
		return errors.New("too many extensions")
	}
	if s.MCP == nil {
		s.MCP = map[string]MCPService{}
	}
	for alias, c := range s.Extensions {
		_, exists := s.MCP[alias]
		def := MCPDefinition{Input: "input", Login: "actor", Department: "department", ReadOnly: true, Keywords: c.Keywords}
		if c.IsAction() {
			if s.ToolWorker.Key == "" {
				return errors.New("missing action worker")
			}
			def.ReadOnly = false
			def.Params = c.actionParams()
		}
		if exists || !providerAlias.MatchString(alias) || !c.valid() || !def.validParams() {
			return errors.New("invalid approved extension or duplicate alias")
		}
		s.MCP[alias] = MCPService{Extension: &c, Transport: c.Protocol, Module: c.Module, Digest: c.Digest, Timeout: c.Timeout, Tools: map[string]MCPDefinition{"run": def}}
	}
	return nil
}
