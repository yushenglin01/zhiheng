package data

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
	"zhiheng/internal/store"
)

// Bind secrets to a specific record AND the originally approved destination.
// Changing a target in services.json must never redirect an existing password.
func credentialBox(master string, c store.PGConnection) (cipher.AEAD, []byte, error) {
	material := sha256.Sum256([]byte("mate/source-pg/v1/" + master))
	block, err := aes.NewCipher(material[:])
	if err != nil {
		return nil, nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	aad := []byte(core.JSON([]string{c.Alias, c.Target, c.Endpoint, c.Login}))
	return box, aad, err
}

func ProtectPassword(master string, c *store.PGConnection, password string) error {
	if len(master) < 48 || password == "" || len(password) > 1024 || strings.IndexByte(password, 0) >= 0 {
		return core.Bad("请填写有效的数据库密码")
	}
	box, aad, e := credentialBox(master, *c)
	if e != nil {
		return e
	}
	c.Secret = box.Seal(nil, nil, []byte(password), aad)
	return nil
}

func ResolveConnection(cfg config.Config, c store.PGConnection) (config.Connection, error) {
	var out config.Connection
	t, ok := cfg.Services.Targets[c.Target]
	if !ok || !c.Active || t.Validate() != nil || c.Endpoint != core.JSON(t) || len(cfg.Key) < 48 {
		return out, core.Bad("连接已停用或目标已变更，请重新登记")
	}
	box, aad, e := credentialBox(cfg.Key, c)
	if e != nil {
		return out, e
	}
	password, e := box.Open(nil, nil, c.Secret, aad)
	if e != nil {
		return out, errors.New("unable to open connection secret")
	}
	if t.Kind() != "postgres" {
		return config.Connection{Name: c.Name, Target: t, Login: c.Login, Password: string(password)}, nil
	}
	opts := url.Values{"sslmode": {"verify-full"}, "sslrootcert": {"system"}}
	if t.AllowPlaintext {
		opts = url.Values{"sslmode": {"disable"}}
	}
	address := url.URL{Scheme: "postgres", Host: net.JoinHostPort(t.Host, strconv.Itoa(t.Port)), User: url.UserPassword(c.Login, string(password)), Path: "/" + t.Database, RawQuery: opts.Encode()}
	out.Name = c.Name
	out.DSN = address.String()
	return out, nil
}

func connectPG(ctx context.Context, alias config.Connection) (*pgx.Conn, error) {
	cfg, e := pgx.ParseConfig(alias.DSN)
	if e != nil {
		return nil, core.Bad("只读连接配置无效")
	}
	cfg.DialFunc = netpolicy.DialContext
	// Permit public connections only with host verification and no fallback
	// to another host or an unencrypted connection.
	if cfg.TLSConfig != nil && !cfg.TLSConfig.InsecureSkipVerify && cfg.TLSConfig.ServerName != "" && len(cfg.Fallbacks) == 0 {
		cfg.DialFunc = netpolicy.DialServiceTLS
	}
	cfg.ConnectTimeout = 6 * time.Second
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.RuntimeParams["statement_timeout"] = "20000"
	cfg.RuntimeParams["timezone"] = "Asia/Shanghai"
	cfg.RuntimeParams["datestyle"] = "ISO, YMD"
	conn, e := pgx.ConnectConfig(ctx, cfg)
	if e != nil {
		return nil, core.Bad("连接失败，请检查网络模式、地址、TLS 证书、凭据和连接白名单")
	}
	// Least-privilege checks complement, but cannot replace, object GRANTs.
	var safe bool
	e = conn.QueryRow(ctx, `SELECT current_setting('transaction_read_only')='on'
   AND NOT (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls)
   AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles r WHERE r.rolname IN
   ('pg_write_all_data','pg_read_server_files','pg_write_server_files','pg_execute_server_program')
   AND pg_catalog.pg_has_role(current_user, r.oid, 'MEMBER'))
   FROM pg_catalog.pg_roles WHERE rolname=current_user`).Scan(&safe)
	if e != nil || !safe {
		_ = conn.Close(context.Background())
		return nil, core.Bad("连接未通过只读检查，请使用受限业务账号并检查数据库权限")
	}
	return conn, nil
}

func CheckConnection(ctx context.Context, alias config.Connection) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if alias.Target.Kind() != "postgres" {
		_, err := readBusinessTable(ctx, alias, nil)
		return err
	}
	conn, err := connectPG(ctx, alias)
	if err != nil {
		return err
	}
	return conn.Close(ctx)
}
