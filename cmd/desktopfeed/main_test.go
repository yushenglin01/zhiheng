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
	"zhiheng/internal/config"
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
	if json.Unmarshal(out.Bytes(), &m) != nil || m.Version != config.Version || !strings.Contains(notice.String(), base64.StdEncoding.EncodeToString(pub)) {
		t.Fatal("missing metadata")
	}
	sig, e := base64.StdEncoding.DecodeString(m.Signature)
	data := fmt.Sprintf("zhiheng.intranet.desktop/v1\nlinux/amd64\n%s\n%d\n%s\n", m.Version, m.Size, m.SHA256)
	if e != nil || !ed25519.Verify(pub, []byte(data), sig) {
		t.Fatal("invalid signature")
	}
}
