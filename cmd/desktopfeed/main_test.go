package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zhiheng/internal/desktoprelease"
)

func TestSign(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := x509.MarshalPKCS8PrivateKey(priv)
	if e != nil {
		t.Fatal(e)
	}
	name := filepath.Join(t.TempDir(), "temporary.pem")
	if e = os.WriteFile(name, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}), 0600); e != nil {
		t.Fatal(e)
	}
	var out, notice bytes.Buffer
	if sign(name, name, &out, &notice) == nil {
		t.Fatal("accepted unrelated file")
	}
	t.Run("native", func(t *testing.T) {
		const target = "darwin/arm64"
		dmg := make([]byte, 1024)
		copy(dmg[512:], "koly")
		for _, tc := range []struct {
			version, arch string
			ok            bool
		}{
			{"1.4.0", "arm64", false},
			{desktoprelease.Version, "x64", false},
			{desktoprelease.Version, "arm64", true},
		} {
			file := filepath.Join(t.TempDir(), "Zhiheng-"+tc.version+"-macOS-"+tc.arch+".dmg")
			if err := os.WriteFile(file, dmg, 0600); err != nil {
				t.Fatal(err)
			}
			var manifest, details bytes.Buffer
			err := signFor(name, file, target, &manifest, &details)
			if !tc.ok {
				if err == nil || manifest.Len() != 0 {
					t.Fatalf("signed a mismatched installer %s", file)
				}
				continue
			}
			var m struct{ Version string }
			if err != nil || json.Unmarshal(manifest.Bytes(), &m) != nil || m.Version != desktoprelease.Version {
				t.Fatal("wrong desktop feed version", manifest.String(), err)
			}
		}
	})
	exe := os.Getenv("ZH_DESKTOP_SIGN_TEST")
	if exe == "" {
		return
	}
	if e = sign(name, exe, &out, &notice); e != nil {
		t.Fatal(e)
	}
	var m struct {
		Version, SHA256, Signature string
		Size                       int64
	}
	if json.Unmarshal(out.Bytes(), &m) != nil || m.Version != desktoprelease.Version || !strings.Contains(notice.String(), base64.StdEncoding.EncodeToString(pub)) {
		t.Fatal("missing metadata")
	}
	sig, e := base64.StdEncoding.DecodeString(m.Signature)
	data := fmt.Sprintf("zhiheng.intranet.desktop/v1\nlinux/amd64\n%s\n%d\n%s\n", m.Version, m.Size, m.SHA256)
	if e != nil || !ed25519.Verify(pub, []byte(data), sig) {
		t.Fatal("invalid signature")
	}
}
