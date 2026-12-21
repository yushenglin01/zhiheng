package server

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

// The installed profiles remain immutable. Each workspace has its own snapshot.
// Browser-provided options never contain network addresses or credential bytes.
type serviceChoice struct {
	Kind        string   `json:"kind"`
	Alias       string   `json:"alias"`
	Active      bool     `json:"active"`
	Model       string   `json:"model,omitempty"`
	Stream      bool     `json:"stream,omitempty"`
	Concurrency int      `json:"concurrency,omitempty"`
	Version     string   `json:"version,omitempty"`
	Timeout     int      `json:"timeout,omitempty"`
	Discovery   string   `json:"discovery,omitempty"`
	Trust       string   `json:"trust,omitempty"`
	Tools       []string `json:"tools,omitempty"`
}

func (v serviceChoice) id() string { return v.Kind + "/" + v.Alias }

type serviceSetting struct {
	Choice      serviceChoice `json:"choice"`
	Fingerprint string        `json:"fingerprint"`
}
type connectionSnapshot struct {
	services config.Services
	revision int64
	selected map[string]serviceSetting
	invalid  map[string]bool
}

func (a *App) services() config.Services {
	if s := a.registry.Load(); s != nil {
		return s.services
	}
	if a.DB == nil {
		return a.Cfg.Services
	}
	// Do not activate a parked endpoint during startup or on a standby node.
	return config.Services{Knowledge: a.Cfg.Services.Knowledge}
}

func registryVersions(base config.Services, k string) []config.Extension {
	if e, ok := base.Extensions[k]; ok {
		return append([]config.Extension{e}, base.RuntimeVersions[k]...)
	}
	return nil
}
func trustOf(e config.Extension) string {
	if e.WriteFiles {
		return "copy"
	}
	if e.ReadFiles {
		return "read"
	}
	return "text"
}
func registryDefaults(base config.Services) map[string]serviceChoice {
	out := map[string]serviceChoice{}
	add := func(v serviceChoice) {
		v.Active = v.Kind != "embedding" && !slices.Contains(base.Staged, v.id())
		out[v.id()] = v
	}
	if _, ok := base.Provider("default"); ok {
		add(serviceChoice{Kind: "model", Alias: "default", Model: base.Model.Name, Concurrency: base.Model.Concurrency, Stream: base.Model.Stream})
	}
	for k, m := range base.Models {
		add(serviceChoice{Kind: "model", Alias: k, Model: m.Name, Concurrency: m.Concurrency, Stream: m.Stream})
	}
	for k, m := range base.Embeddings {
		add(serviceChoice{Kind: "embedding", Alias: k, Model: m.Name})
	}
	for k, p := range base.MCP {
		if p.Extension == nil {
			add(serviceChoice{Kind: "mcp", Alias: k, Tools: slices.Sorted(maps.Keys(p.Tools)), Timeout: p.Timeout, Discovery: "auto"})
		}
	}
	for k, e := range base.Extensions {
		add(serviceChoice{Kind: "extension", Alias: k, Version: e.Version, Trust: trustOf(e), Timeout: e.Timeout, Discovery: "auto"})
	}
	return out
}

// Only hash non-credential identity. Operator rotations at the same endpoint
// remain valid. If the destination changes, require a new approval in the UI.
func serviceStamp(base config.Services, v serviceChoice) string {
	switch v.Kind {
	case "model":
		p, ok := base.Provider(v.Alias)
		if !ok || v.Alias == "local" {
			return ""
		}
		p.Key = ""
		return tokenHash(core.JSON(p))
	case "embedding":
		p, ok := base.Embeddings[v.Alias]
		if !ok {
			return ""
		}
		p.Key = ""
		return tokenHash(core.JSON(p))
	case "mcp":
		p, ok := base.MCP[v.Alias]
		if !ok || p.Extension != nil {
			return ""
		}
		p.Key = ""
		p.DelegationSeed = ""
		return tokenHash(core.JSON(p))
	case "extension":
		for _, e := range registryVersions(base, v.Alias) {
			if e.Version == v.Version {
				return tokenHash(core.JSON(e))
			}
		}
	}
	return ""
}
func effectiveChoice(base config.Services, v serviceChoice) (config.ModelService, config.MCPService, config.Extension, error) {
	var m config.ModelService
	var t config.MCPService
	var x config.Extension
	bad := core.Bad("请选择获准的服务、版本、工具和参数范围")
	if serviceStamp(base, v) == "" {
		return m, t, x, bad
	}
	switch v.Kind {
	case "model":
		m, _ = base.Provider(v.Alias)
		if v.Model != m.Name && !slices.Contains(m.AllowedModels, v.Model) || v.Concurrency < 0 || v.Concurrency > 256 || m.Concurrency > 0 && (v.Concurrency == 0 || v.Concurrency > m.Concurrency) || v.Stream && !m.Stream ||
			v.Version != "" || v.Trust != "" || v.Discovery != "" || len(v.Tools) > 0 || v.Timeout != 0 {
			return m, t, x, bad
		}
		if v.Model != m.Name && !slices.Contains(m.AllowedModels, m.Name) {
			m.AllowedModels = append(slices.Clone(m.AllowedModels), m.Name)
		}
		m.Name, m.Concurrency, m.Stream = v.Model, v.Concurrency, v.Stream
	case "embedding":
		if v.Model != base.Embeddings[v.Alias].Name || v.Version != "" || v.Timeout != 0 || v.Trust != "" || v.Stream || v.Discovery != "" || v.Concurrency != 0 || len(v.Tools) > 0 {
			return m, t, x, bad
		}
	case "mcp", "extension":
		if !slices.Contains([]string{"auto", "menu", "manual"}, v.Discovery) || v.Model != "" || v.Stream || v.Concurrency != 0 || v.Timeout < 0 || v.Timeout > 45 {
			return m, t, x, bad
		}
		if v.Kind == "mcp" {
			t = base.MCP[v.Alias]
			if v.Trust != "" || v.Version != "" || len(v.Tools) == 0 || len(v.Tools) > len(t.Tools) || t.Timeout > 0 && (v.Timeout == 0 || v.Timeout > t.Timeout) {
				return m, t, x, bad
			}
			subset := map[string]config.MCPDefinition{}
			for _, k := range v.Tools {
				d, ok := t.Tools[k]
				if _, dup := subset[k]; !ok || dup || !d.ReadOnly {
					return m, t, x, bad
				}
				subset[k] = d
			}
			t.Tools, t.Timeout, t.Discovery = subset, v.Timeout, v.Discovery
		} else {
			for _, e := range registryVersions(base, v.Alias) {
				if e.Version == v.Version {
					x = e
					break
				}
			}
			if len(v.Tools) > 0 || x.Timeout > 0 && (v.Timeout == 0 || v.Timeout > x.Timeout) {
				return m, t, x, bad
			}
			switch v.Trust {
			case "text":
				x.ReadFiles = false
				x.WriteFiles = false
			case "read":
				if !x.ReadFiles {
					return m, t, x, bad
				}
				x.WriteFiles = false
			case "copy":
				if !x.WriteFiles {
					return m, t, x, bad
				}
			default:
				return m, t, x, bad
			}
			x.Timeout = v.Timeout
		}
	default:
		return m, t, x, bad
	}
	return m, t, x, nil
}

func buildSnapshot(base config.Services, rev int64, stored map[string]serviceSetting) (*connectionSnapshot, error) {
	snap := &connectionSnapshot{services: base, revision: rev, selected: map[string]serviceSetting{}, invalid: map[string]bool{}}
	svc := &snap.services
	svc.Model = config.ModelService{}
	svc.Models = map[string]config.ModelService{}
	svc.MCP = map[string]config.MCPService{}
	svc.Extensions = map[string]config.Extension{}
	svc.Vector = config.Embedding{}
	for key, initial := range registryDefaults(base) {
		v := initial
		if old, ok := stored[key]; ok {
			v = old.Choice
			if v.id() != key || old.Fingerprint == "" || serviceStamp(base, v) != old.Fingerprint {
				snap.invalid[key] = true
				v = initial
				v.Active = false
			}
		}
		m, t, x, e := effectiveChoice(base, v)
		if e != nil {
			snap.invalid[key] = true
			v = initial
			v.Active = false
		}
		snap.selected[key] = serviceSetting{Choice: v, Fingerprint: serviceStamp(base, v)}
		if !v.Active {
			continue
		}
		switch v.Kind {
		case "model":
			if v.Alias == "default" {
				svc.Model = m
			} else {
				svc.Models[v.Alias] = m
			}
		case "embedding":
			if svc.Vector.Endpoint != "" {
				return nil, core.Bad("只能指定一个默认向量服务")
			}
			svc.Vector = base.Embeddings[v.Alias]
		case "mcp":
			svc.MCP[v.Alias] = t
		case "extension":
			svc.Extensions[v.Alias] = x
		}
	}
	if err := svc.MountApproved(); err != nil {
		return nil, err
	}
	for k := range svc.Extensions {
		v := svc.MCP[k]
		v.Discovery = snap.selected["extension/"+k].Choice.Discovery
		svc.MCP[k] = v
	}
	return snap, nil
}
func (a *App) readRegistry(db *gorm.DB) (int64, map[string]serviceSetting, error) {
	var row struct {
		Revision int64
		Settings string
	}
	if err := db.Raw("SELECT revision,settings::text AS settings FROM ai_service_registry WHERE id=1").Scan(&row).Error; err != nil {
		return 0, nil, err
	}
	var settings map[string]serviceSetting
	if row.Revision < 1 || json.Unmarshal([]byte(row.Settings), &settings) != nil || settings == nil {
		return 0, nil, core.Conflict
	}
	return row.Revision, settings, nil
}
func (a *App) loadConnections(db *gorm.DB) error {
	a.registryWrite.Lock()
	defer a.registryWrite.Unlock()
	rev, stored, err := a.readRegistry(db)
	if err != nil {
		return err
	}
	snap, err := buildSnapshot(a.Cfg.Services, rev, stored)
	if err != nil {
		return err
	}
	a.registry.Store(snap)
	return nil
}
func registryKey(kind, alias string) string { return strings.Join([]string{kind, alias}, "/") }
