package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strconv"
)

type DesktopProfile struct {
	PublicPort       int      `json:"publicPort"`
	PrivatePort      int      `json:"privatePort"`
	DatabasePort     int      `json:"databasePort"`
	RuntimePort      int      `json:"runtimePort"`
	DatabasePassword string   `json:"databasePassword"`
	AdminPassword    string   `json:"adminPassword"`
	Secret           string   `json:"secret"`
	Services         Services `json:"services"`
}

// Local desktop services are never selected from the surrounding shell or
// the server deployment's .env. Server names, user and database are fixed.
func Desktop(data []byte, projects string) (Config, error) {
	return desktopProfile(data, projects, false)
}

// NativeDesktop can ask the OS for a free public loopback port. The private
// issuer, PostgreSQL and Rill ports remain fixed for the lifetime of a profile.
func NativeDesktop(data []byte, projects string) (Config, error) {
	return desktopProfile(data, projects, true)
}

func desktopProfile(data []byte, projects string, autoPort bool) (Config, error) {
	var p DesktopProfile
	bad := errors.New("本机配置无效，请核对端口、密码强度及服务设置")
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if !json.Valid(data) || d.Decode(&p) != nil || !filepath.IsAbs(projects) || len(p.DatabasePassword) < 16 || len(p.AdminPassword) < 14 || len(p.AdminPassword) > 72 || len(p.Secret) < 48 || p.DatabasePassword == p.AdminPassword || p.Secret == p.DatabasePassword || p.Secret == p.AdminPassword {
		return Config{}, bad
	}
	seen := map[int]bool{}
	for i, v := range []int{p.PublicPort, p.PrivatePort, p.DatabasePort, p.RuntimePort} {
		if i == 0 && v == 0 && autoPort {
			continue
		}
		if v < 1024 || v > 65535 || seen[v] {
			return Config{}, bad
		}
		seen[v] = true
	}
	addr := func(n int) string { return "127.0.0.1:" + strconv.Itoa(n) }
	pg := url.URL{Scheme: "postgres", Host: addr(p.DatabasePort), User: url.UserPassword("zhiheng_desktop", p.DatabasePassword), Path: "/zhiheng_desktop", RawQuery: "sslmode=disable"}
	c := Config{AdminPass: p.AdminPassword, Key: p.Secret, DB: pg.String(), ProjectPath: projects, Addr: addr(p.PublicPort), PrivateAddr: addr(p.PrivatePort), PublicURL: "http://" + addr(p.PublicPort), PrivateURL: "http://" + addr(p.PrivatePort), RuntimeURL: "http://" + addr(p.RuntimePort), SessionSuffix: "_desktop", Services: p.Services}
	return c.validateServices()
}
