package data

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func TestReadOnlyCredential(t *testing.T) {
	target := config.PGTarget{Host: "sales.intranet", Database: "reports", Port: 5432}
	cfg := config.Config{Key: strings.Repeat("K", 64), Services: config.Services{Targets: map[string]config.PGTarget{"sales": target}}}
	const pw = "fields@/+#&=?[]你好%!\\$"
	c := store.PGConnection{Alias: "@1122334455667788", Target: "sales", Login: "reader", Active: true, Endpoint: core.JSON(target)}
	if e := ProtectPassword(cfg.Key, &c, pw); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(c.Secret, []byte(pw)) {
		t.Fatal("unencrypted")
	}
	again := c
	_ = ProtectPassword(cfg.Key, &again, pw)
	if bytes.Equal(again.Secret, c.Secret) {
		t.Fatal("reused nonce")
	}
	raw, _ := json.Marshal(c)
	if strings.Contains(strings.ToLower(string(raw)), "secret") || bytes.Contains(raw, []byte(target.Host)) {
		t.Fatal("leaked connection internals")
	}
	item, e := ResolveConnection(cfg, c)
	if e != nil {
		t.Fatal(e)
	}
	u, e := url.Parse(item.DSN)
	if e != nil {
		t.Fatal(e)
	}
	got, _ := u.User.Password()
	if got != pw || u.User.Username() != "reader" || u.Query().Get("sslmode") != "verify-full" || u.Query().Get("sslrootcert") != "system" {
		t.Fatal("unsafe connection settings")
	}
	other := c
	other.Login = "other"
	if _, e := ResolveConnection(cfg, other); e == nil {
		t.Fatal("copied secret")
	}
	other = c
	other.Active = false
	if _, e := ResolveConnection(cfg, other); e == nil {
		t.Fatal("disabled")
	}
	target.Host = "not-the-original-database.intranet"
	cfg.Services.Targets["sales"] = target
	if _, e := ResolveConnection(cfg, c); e == nil {
		t.Fatal("rerouted credential")
	}
}
