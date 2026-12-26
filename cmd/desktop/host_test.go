package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zhiheng/internal/config"
	"zhiheng/internal/desktoprelease"
)

func TestDesktopVersion(t *testing.T) {
	var out bytes.Buffer
	var reply hostReply
	err := hostCommand(t.Context(), []string{"--version"}, strings.NewReader(""), &out)
	if err != nil || json.Unmarshal(out.Bytes(), &reply) != nil || reply.Version != desktoprelease.Version {
		t.Fatal("unexpected desktop version", out.String(), err)
	}
}

func TestPublicPlatformHandshake(t *testing.T) {
	for _, tc := range []struct {
		name              string
		enabled, demo, ok bool
	}{
		{"public production", true, false, true},
		{"private production", false, false, false},
		{"demo", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/readyz" {
					_ = json.NewEncoder(w).Encode(map[string]string{"status": "ready"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ready": true, "version": config.Version, "hasSession": false,
					"demo": tc.demo, "publicNetwork": tc.enabled,
				})
			}))
			defer srv.Close()
			reply, err := readPlatform(t.Context(), srv.URL, true, srv.Client())
			if (err == nil) != tc.ok || reply.PublicNetwork != tc.ok {
				t.Errorf("public probe: %+v %v", reply, err)
			}
		})
	}
}

func TestDesktopProbe(t *testing.T) {
	if public, err := platformNetwork(t.Context(), "https://8.8.8.8"); err != nil || !public {
		t.Fatal("public IP must use the public handshake", err)
	}
	if private(t.Context(), "https://8.8.8.8") == nil {
		t.Fatal("public IP accepted for desktop updates")
	}
	bad := []string{"http://8.8.8.8", "https://169.254.169.254", "http://user@127.0.0.1", "http://127.0.0.1?auth=secret", "https://127.0.0.1/path"}
	for _, origin := range bad {
		if _, err := probePlatform(t.Context(), origin); err == nil {
			t.Fatal("accepted", origin)
		}
	}
	for _, kind := range []string{"ok", "wrong-server", "off", "redirect", "html", "large"} {
		t.Run(kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Cookie") != "" {
					t.Error("unexpected credential or method")
				}
				if kind == "redirect" {
					http.Redirect(w, r, "/next", 302)
					return
				}
				if kind == "html" {
					w.Write([]byte("<html>ok</html>"))
					return
				}
				if r.URL.Path == "/readyz" {
					w.Write([]byte(`{"status":"ready"}`))
					return
				}
				if r.URL.Path != "/api/info" {
					t.Error(r.URL.Path)
				}
				if kind == "large" {
					w.Write(bytes.Repeat([]byte(" "), 65537))
				}
				info := map[string]any{"ready": kind != "off", "version": config.Version, "demo": true}
				if kind != "wrong-server" {
					info["hasSession"] = false
				}
				_ = json.NewEncoder(w).Encode(info)
			}))
			defer srv.Close()
			var out bytes.Buffer
			err := hostCommand(t.Context(), []string{"probe", srv.URL}, strings.NewReader(""), &out)
			var reply hostReply
			if kind != "ok" {
				if err == nil {
					t.Error("accepted", kind)
				}
				return
			}
			if err != nil || json.Unmarshal(out.Bytes(), &reply) != nil || reply.Origin != srv.URL || reply.Version != config.Version {
				t.Fatal(err, out.String())
			}
		})
	}
}

func TestNativeUpdates(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p := layout{profiles: t.TempDir()}
	const target = "darwin/arm64"
	data := make([]byte, 1024)
	copy(data[512:], "koly")
	m := updateManifest{Version: "99.10.2", Size: int64(len(data)), SHA256: digest(data)}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, m.messageFor(target)))
	public := base64.StdEncoding.EncodeToString(pub)
	if m.verify(public) || m.verifyFor(public, "darwin/amd64", 10000) || m.verifyFor(public, target, 3) {
		t.Fatal("accepted wrong target or size")
	}
	run := func(action string, payload []byte) (hostReply, error) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/desktop/darwin-arm64/release.json":
				_ = json.NewEncoder(w).Encode(m)
			case "/desktop/darwin-arm64/99.10.2/Zhiheng.dmg":
				_, _ = w.Write(payload)
			default:
				t.Errorf("unexpected request %s", r.URL.Path)
				w.WriteHeader(404)
			}
		}))
		defer srv.Close()
		return p.getInstaller(context.Background(), srv.Client(), updatePolicy{Origin: srv.URL, PublicKey: public}, target, action)
	}
	if reply, err := run("check-updates", nil); err != nil || reply.Version != m.Version || reply.Path != "" {
		t.Fatal(reply, err)
	}
	for _, payload := range [][]byte{data[:3], make([]byte, len(data)), append(bytes.Clone(data), 1)} {
		if _, err := run(m.Version, payload); err == nil {
			t.Fatal("accepted invalid content")
		}
	}
	if _, err := run("99.0.1", data); err == nil {
		t.Fatal("downloaded different version")
	}
	if entries, e := os.ReadDir(p.profiles); e != nil || len(entries) != 0 {
		t.Fatal("partial file remains", e)
	}
	reply, err := run(m.Version, data)
	if err != nil || filepath.Base(reply.Path) != "Zhiheng.dmg" {
		t.Fatal(reply, err)
	}
	saved, err := os.ReadFile(reply.Path)
	if err != nil || !bytes.Equal(saved, data) {
		t.Fatal("package content", err)
	}
	for _, version := range []string{desktoprelease.Version, "1.4.0"} {
		m.Version = version
		m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, m.messageFor(target)))
		for _, action := range []string{"auto-check", "check-updates", version} {
			if reply, err := run(action, nil); err != nil || reply != (hostReply{}) {
				t.Fatalf("offered current or older version %s on %s: %+v, %v", version, action, reply, err)
			}
		}
	}
}
