// Package config is the only place where process secrets are read.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"zhiheng/internal/netpolicy"
)

const Version = "1.4.0"

var Shanghai, _ = time.LoadLocation("Asia/Shanghai")

type Connection struct {
	Target   PGTarget `json:"-"`
	Login    string   `json:"-"`
	Password string   `json:"-"`
	Name     string   `json:"name"`
	DSN      string   `json:"dsn"`
}
type OIDC struct {
	Code             string `json:"code,omitempty"`
	Name             string `json:"name,omitempty"`
	SelfLink         bool   `json:"selfLink,omitempty"`
	Issuer           string `json:"issuer"`
	ClientID         string `json:"clientId"`
	ClientSecret     string `json:"clientSecret"`
	AuthorizationURL string `json:"authorizationUrl"`
	TokenURL         string `json:"tokenUrl"`
	JWKSURL          string `json:"jwksUrl"`
}

func (o OIDC) Validate() error {
	if o == (OIDC{}) {
		return nil
	}
	if o.ClientID == "" || o.ClientSecret == "" || len(o.Issuer) > 512 {
		return errors.New("incomplete OIDC configuration")
	}
	host := ""
	for _, raw := range []string{o.Issuer, o.AuthorizationURL, o.TokenURL, o.JWKSURL} {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "{}\\\r\n") || (host != "" && host != u.Host) {
			return errors.New("OIDC endpoints must share a single internal HTTPS origin")
		}
		host = u.Host
	}
	return nil
}

// PGTarget is approved by deployment operators. The UI cannot submit hostnames,
// DSNs, connection options or TLS settings.
type PGTarget struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Database       string `json:"database"`
	AllowPlaintext bool   `json:"allowPlaintext"`
	Engine         string `json:"engine,omitempty"`
}

func (p PGTarget) Kind() string {
	if p.Engine == "" {
		return "postgres"
	}
	return p.Engine
}
func (p PGTarget) Validate() error {
	if !slices.Contains([]string{"postgres", "mysql", "mariadb", "clickhouse"}, p.Kind()) {
		return errors.New("invalid engine")
	}
	if p.Kind() != "postgres" && slices.Contains([]string{"mysql", "information_schema", "performance_schema", "sys", "system"}, strings.ToLower(p.Database)) {
		return errors.New("system database not allowed")
	}
	if p.Port < 1 || p.Port > 65535 || !regexp.MustCompile("^[a-zA-Z0-9_.-]{1,63}$").MatchString(p.Database) ||
		len(p.Host) > 253 || (net.ParseIP(p.Host) == nil && !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9.-]*$").MatchString(p.Host)) {
		return errors.New("invalid PostgreSQL target")
	}
	return nil
}

type OpenAPI struct {
	Enabled     bool `json:"enabled"`
	Interactive bool `json:"interactive"`
}
type Services struct {
	Langfuse           Langfuse                     `json:"langfuse,omitempty"`
	OpenAPI            OpenAPI                      `json:"openapi,omitempty"`
	A2A                bool                         `json:"a2a,omitempty"`
	MemoryBackends     map[string]MemoryBackend     `json:"memoryBackends,omitempty"`
	Staged             []string                     `json:"staged,omitempty"`
	RuntimeVersions    map[string][]Extension       `json:"runtimeVersions,omitempty"`
	ToolCredentials    map[string]map[string]string `json:"toolCredentials,omitempty"`
	Embeddings         map[string]Embedding         `json:"embeddings,omitempty"`
	Vector             Embedding                    `json:"-"`
	LibraryFolders     map[string]LibraryFolder     `json:"libraryFolders,omitempty"`
	Portals            map[string]Portal            `json:"portals,omitempty"`
	Channels           map[string]Channel           `json:"channels,omitempty"`
	ToolWorker         ToolWorker                   `json:"toolWorker,omitempty"`
	Extensions         map[string]Extension         `json:"extensions,omitempty"`
	Hooks              map[string]Webhook           `json:"webhooks,omitempty"`
	Spaces             map[string]SpacePolicy       `json:"workspaces,omitempty"`
	Media              map[string]MediaService      `json:"media,omitempty"`
	ApprovedTransforms []string                     `json:"approvedTransforms"`
	MCP                map[string]MCPService        `json:"mcp"`
	Targets            map[string]PGTarget          `json:"postgresTargets"`
	Databases          map[string]PGTarget          `json:"databaseTargets,omitempty"`
	OIDCProviders      []OIDC                       `json:"oidcProviders,omitempty"`
	OIDC               OIDC                         `json:"oidc"`
	Sources            map[string]Connection        `json:"sources"`
	Model              ModelService                 `json:"model"`
	Models             map[string]ModelService      `json:"models"`
	Knowledge          struct {
		Endpoint string `json:"endpoint"`
		Scopes   map[string]struct {
			Key   string            `json:"key"`
			Bases []string          `json:"bases"`
			Write map[string]string `json:"writeKeys,omitempty"`
		} `json:"scopes"`
	} `json:"knowledge"`
}
type Config struct {
	SessionSuffix                                                                         string
	Addr, PrivateAddr, PublicURL, PrivateURL, RuntimeURL, ProjectPath, DB, AdminPass, Key string
	Demo, Secure, PublicNetwork                                                           bool
	Services                                                                              Services
}

func env(k, d string) string {
	if v := os.Getenv("ZH_" + k); v != "" {
		return v
	}
	return d
}
func secret(k string) (string, error) {
	if file := env(k+"_FILE", ""); file != "" {
		b, e := os.ReadFile(file)
		if e != nil {
			return "", fmt.Errorf("cannot read %s secret", k)
		}
		return strings.TrimSpace(string(b)), nil
	}
	return env(k, ""), nil
}
func Random(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic("OS random unavailable")
	}
	return hex.EncodeToString(b)
}
func Load() (Config, error) {
	c := Config{Addr: env("ADDR", ":8080"), PrivateAddr: env("PRIVATE_ADDR", ":8081"), PublicURL: strings.TrimSuffix(env("PUBLIC_URL", "http://127.0.0.1:8710"), "/"), PrivateURL: env("PRIVATE_URL", "http://app:8081"), RuntimeURL: env("RUNTIME_URL", "http://rill:8080"), ProjectPath: env("PROJECTS", "/projects"), Demo: env("MODE", "production") == "demo"}
	if mode := env("MODE", "production"); mode != "demo" && mode != "production" {
		return c, errors.New("ZH_MODE must be production or demo")
	}
	for _, raw := range []string{c.PublicURL, c.PrivateURL, c.RuntimeURL} {
		u, e := url.Parse(raw)
		if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Path != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return c, errors.New("expected valid HTTP(S) origins without path or credentials")
		}
	}
	c.SessionSuffix = os.Getenv("ZH_SESSION_SUFFIX")
	if c.SessionSuffix != "" && (!c.Demo || !regexp.MustCompile(`^_[a-z0-9_]{1,20}$`).MatchString(c.SessionSuffix)) {
		return c, errors.New("invalid demo session suffix")
	}
	c.Secure = strings.HasPrefix(c.PublicURL, "https://")
	host, _ := url.Parse(c.PublicURL)
	switch env("NETWORK_MODE", "intranet") {
	case "intranet":
	case "public":
		if c.Demo || !netpolicy.Origin(c.PublicURL, false) || net.ParseIP(host.Hostname()) != nil || !strings.Contains(host.Hostname(), ".") {
			return c, errors.New("public networking requires production mode and a canonical HTTPS domain in ZH_PUBLIC_URL")
		}
		c.PublicNetwork = true
	default:
		return c, errors.New("ZH_NETWORK_MODE must be intranet or public")
	}
	if !c.Secure && host.Hostname() != "localhost" && !net.ParseIP(host.Hostname()).IsLoopback() {
		return c, errors.New("HTTPS required outside loopback")
	}
	if c.Demo && host.Hostname() != "localhost" && !net.ParseIP(host.Hostname()).IsLoopback() {
		return c, errors.New("demo must use loopback")
	}
	var err error
	if c.AdminPass, err = secret("ADMIN_PASSWORD"); err != nil {
		return c, err
	}
	if c.Key, err = secret("SECRET"); err != nil {
		return c, err
	}
	if len(c.Key) < 48 || len(c.AdminPass) < 14 || len(c.AdminPass) > 72 {
		return c, errors.New("ZH_SECRET >=48 characters and ZH_ADMIN_PASSWORD 14..72 bytes required")
	}
	c.DB = env("DATABASE_URL", "")
	if c.DB == "" {
		pw, e := secret("DB_PASSWORD")
		if e != nil || len(pw) < 16 {
			return c, errors.New("database password missing")
		}
		c.DB = "postgres://zhiheng:" + url.QueryEscape(pw) + "@db:5432/zhiheng?sslmode=disable"
	}
	if file := env("SERVICES_FILE", ""); file != "" {
		f, e := os.Open(file)
		if e != nil {
			return c, errors.New("services file unavailable")
		}
		defer f.Close()
		dec := json.NewDecoder(f)
		dec.DisallowUnknownFields()
		if e = dec.Decode(&c.Services); e != nil || dec.Decode(new(any)) != io.EOF {
			return c, errors.New("invalid services file")
		}
	}
	return c.validateServices()
}
func (c Config) validateServices() (Config, error) {
	if err := c.Services.Langfuse.Validate(); err != nil {
		return c, err
	}
	if c.Services.OpenAPI.Interactive && !c.Services.OpenAPI.Enabled {
		return c, errors.New("interactive API tools require the OpenAPI catalog")
	}
	for _, digest := range c.Services.ApprovedTransforms {
		if !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(digest) {
			return c, errors.New("invalid approved transformation")
		}
	}
	if c.Services.Targets == nil {
		c.Services.Targets = map[string]PGTarget{}
	}
	for key, t := range c.Services.Databases {
		if _, exists := c.Services.Targets[key]; exists || t.Engine == "" {
			return c, errors.New("duplicate destination or missing engine")
		}
		c.Services.Targets[key] = t
	}
	for key, t := range c.Services.Targets {
		if !regexp.MustCompile("^[a-z][a-z0-9_]{0,40}$").MatchString(key) || t.Validate() != nil {
			return c, errors.New("invalid approved destination")
		}
	}
	for k, v := range c.Services.Sources {
		if !regexp.MustCompile("^[a-z][a-z0-9_]{0,40}$").MatchString(k) || v.DSN == "" || v.Name == "" {
			return c, errors.New("invalid source alias")
		}
	}
	for scope, grant := range c.Services.Knowledge.Scopes {
		i := strings.LastIndex(scope, "/")
		if i < 1 || !map[string]bool{"member": true, "manager": true, "admin": true}[scope[i+1:]] || strings.TrimSpace(grant.Key) == "" || len(grant.Bases) == 0 {
			return c, errors.New("invalid knowledge grant")
		}
		for base, key := range grant.Write {
			if !slices.Contains(grant.Bases, base) || !regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$").MatchString(base) || strings.TrimSpace(key) != key || key == grant.Key || len(key) < 16 || strings.ContainsAny(key, "\r\n\x00") || !strings.HasPrefix(c.Services.Knowledge.Endpoint, "https://") {
				return c, errors.New("invalid knowledge write grant")
			}
		}
		for _, base := range grant.Bases {
			if strings.TrimSpace(base) == "" {
				return c, errors.New("empty knowledge base ID")
			}
		}
	}
	for _, raw := range []string{c.Services.Model.Endpoint, c.Services.Knowledge.Endpoint} {
		if raw == "" {
			continue
		}
		u, e := url.Parse(raw)
		if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return c, errors.New("invalid internal service endpoint")
		}
	}
	if e := c.validatePortals(); e != nil {
		return c, e
	}
	if e := c.Services.validateChannels(); e != nil {
		return c, e
	}
	if e := c.Services.validateHooks(); e != nil {
		return c, e
	}
	if e := c.Services.validateMedia(); e != nil {
		return c, e
	}
	if e := c.Services.validateFolders(); e != nil {
		return c, e
	}
	if e := c.Services.validateTools(); e != nil {
		return c, e
	}
	if e := c.Services.mountExtensions(); e != nil {
		return c, e
	}
	if e := c.Services.checkCatalog(); e != nil {
		return c, e
	}
	if e := c.Services.checkSpaces(); e != nil {
		return c, e
	}
	if e := c.Services.validateProviders(); e != nil {
		return c, e
	}
	if e := c.Services.checkIdentities(c.Secure, c.Demo); e != nil {
		return c, e
	}
	if c.Services.Model.Endpoint != "" && c.Services.Model.Name == "" {
		return c, errors.New("missing model name")
	}
	return c, nil
}
