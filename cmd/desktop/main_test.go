//go:build !windows

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func isolated(t *testing.T) layout {
	t.Helper()
	path := filepath.Join(t.TempDir(), "内网 桌面")
	t.Setenv("HOME", path)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	p, e := directories()
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func TestManagedFiles(t *testing.T) {
	p := isolated(t)
	first := []byte("program")
	if e := p.install("https://zh.corp", first); e != nil {
		t.Fatal(e)
	}
	if _, e := p.verified(); e != nil {
		t.Fatal(e)
	}
	if e := p.install("https://zh.corp", []byte("next")); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(p.entry(), `Exec="`+p.bin+`" --page ask`) {
		t.Fatal("no desktop shortcut")
	}
	if e := os.WriteFile(p.desktop, []byte("customized"), 0600); e != nil {
		t.Fatal(e)
	}
	if p.uninstall() == nil || p.install("https://zh.corp", first) == nil {
		t.Fatal("replaced edits")
	}
	if e := os.WriteFile(p.desktop, []byte(p.entry()), 0600); e != nil {
		t.Fatal(e)
	}
	if e := p.uninstall(); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(t.TempDir(), p.bin); e != nil {
		t.Fatal(e)
	}
	if p.install("https://zh.corp", first) == nil {
		t.Fatal("overwrote link")
	}
}
func TestDesktopTargets(t *testing.T) {
	p := isolated(t)
	for _, url := range []string{"http://intra.example", "https://10.0.0.1/ask", "https://user@intranet", "javascript:alert(1)", "http://8.8.8.8", "https://169.254.169.254", "--no-sandbox"} {
		if validOrigin(url) {
			t.Fatalf("accepted %s", url)
		}
	}
	if _, e := p.arguments("https://intranet", "/untrusted"); e == nil {
		t.Fatal("accepted arbitrary page")
	}
	args, e := p.arguments("https://intranet", "agents")
	if e != nil || !slices.Contains(args, "--app=https://intranet/agents") || !strings.HasPrefix(args[0], "--user-data-dir="+p.profiles) || slices.Contains(args, "--no-sandbox") || slices.Contains(args, "--ignore-certificate-errors") {
		t.Fatal(e, args)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere", 302) }))
	defer server.Close()
	if check(t.Context(), server.URL) == nil {
		t.Fatal("followed redirect")
	}
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data%u"))
	if _, e := directories(); e == nil {
		t.Fatal("field code injection")
	}
}

// Run the real Linux binary as an unprivileged account on an isolated tmpfs.
// The browser probe captures only the arguments passed by the launcher.
func TestDesktopExecutable(t *testing.T) {
	exe := os.Getenv("ZH_QA_DESKTOP")
	if exe == "" {
		t.Skip("requires make desktop-test")
	}
	p := isolated(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" || r.Header.Get("Cookie") != "" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	tools := t.TempDir()
	if e := os.WriteFile(filepath.Join(tools, "chromium"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", tools+":/bin:/usr/bin")
	run := func(name string, args ...string) string {
		t.Helper()
		out, e := exec.Command(name, args...).CombinedOutput()
		if e != nil {
			t.Fatal(e, string(out))
		}
		return string(out)
	}
	run(exe, "--install", server.URL)
	run(p.bin, "--check")
	for page, suffix := range map[string]string{"home": "/", "ask": "/ask", "agents": "/agents"} {
		out := run(p.bin, "--page", page)
		if !strings.Contains(out, "--app="+server.URL+suffix+"\n") || !strings.Contains(out, "--user-data-dir="+p.profiles) {
			t.Fatalf("missing argument %s", out)
		}
	}
	run(exe, "--install", server.URL)
	run(p.bin, "--uninstall")
	if _, e := os.Stat(p.desktop); !os.IsNotExist(e) {
		t.Fatal("shortcut still present")
	}
	if _, e := os.Stat(p.profiles); e != nil {
		t.Fatal("profile disappeared")
	}
}
