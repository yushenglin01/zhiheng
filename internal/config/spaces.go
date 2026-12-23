package config

import (
	"errors"
	"strconv"
)

// Except shared inference endpoints every external data boundary is opt-in.
// No tenant may supply a DSN or a destination outside the operator registry.
type SpacePolicy struct {
	Langfuse       bool     `json:"langfuse,omitempty"`
	MemoryBackends []string `json:"memoryBackends,omitempty"`
	Extensions     []string `json:"extensions,omitempty"`
	Hooks          []string `json:"webhooks,omitempty"`
	Sources        []string `json:"sources,omitempty"`
	Databases      []string `json:"databases,omitempty"`
	MCP            []string `json:"mcp,omitempty"`
	Knowledge      []string `json:"knowledge,omitempty"`
	Media          []string `json:"media,omitempty"`
}

func allowedSubset[T any](m map[string]T, keys []string) map[string]T {
	out := make(map[string]T, len(keys))
	for _, key := range keys {
		if v, ok := m[key]; ok {
			out[key] = v
		}
	}
	return out
}
func (s Services) ForSpace(id int64) Services {
	if id == 0 {
		return s
	}
	p := s.Spaces[strconv.FormatInt(id, 10)]
	s.Spaces = nil
	s.ToolWorker = ToolWorker{}
	if !p.Langfuse {
		s.Langfuse = Langfuse{}
	}
	portals := map[string]Portal{}
	for alias, p := range s.Portals {
		if p.SpaceID == id {
			portals[alias] = p
		}
	}
	s.Portals = portals
	links := map[string]Channel{}
	for alias, c := range s.Channels {
		if c.SpaceID == id {
			links[alias] = c
		}
	}
	s.Channels = links
	s.MemoryBackends = allowedSubset(s.MemoryBackends, p.MemoryBackends)
	s.Hooks = allowedSubset(s.Hooks, p.Hooks)
	s.Sources = allowedSubset(s.Sources, p.Sources)
	s.Targets = allowedSubset(s.Targets, p.Databases)
	s.Databases = nil
	s.Extensions = allowedSubset(s.Extensions, p.Extensions)
	for k, ext := range s.Extensions {
		if ext.IsAction() {
			delete(s.Extensions, k)
		}
	}
	s.RuntimeVersions = allowedSubset(s.RuntimeVersions, p.Extensions)
	s.ToolCredentials = allowedSubset(s.ToolCredentials, p.MCP)
	s.MCP = allowedSubset(s.MCP, p.MCP)
	for k := range s.MCP {
		if s.MCP[k].Extension != nil {
			delete(s.MCP, k)
		}
	}
	if err := s.mountExtensions(); err != nil {
		s.Extensions = nil
	}
	s.Knowledge.Scopes = allowedSubset(s.Knowledge.Scopes, p.Knowledge)
	if len(s.Knowledge.Scopes) == 0 {
		s.Knowledge.Endpoint = ""
	}
	s.Media = allowedSubset(s.Media, p.Media)
	return s
}
func (s Services) checkSpaces() error {
	for k, p := range s.Spaces {
		id, e := strconv.ParseInt(k, 10, 64)
		if e != nil || id < 1 || id > 8 || strconv.FormatInt(id, 10) != k {
			return errors.New("invalid workspace number")
		}
		c := s.ForSpace(id)
		if p.Langfuse && s.Langfuse.Endpoint == "" {
			return errors.New("unknown workspace tracing destination")
		}
		if len(c.MemoryBackends) != len(p.MemoryBackends) || len(c.MCP) != len(p.MCP)+len(p.Extensions) || len(c.Extensions) != len(p.Extensions) || len(c.Hooks) != len(p.Hooks) || len(c.Sources) != len(p.Sources) || len(c.Targets) != len(p.Databases) || len(c.Media) != len(p.Media) || len(c.Knowledge.Scopes) != len(p.Knowledge) {
			return errors.New("unknown or duplicate workspace binding")
		}
	}
	return nil
}
