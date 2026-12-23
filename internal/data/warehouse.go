package data

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
)

var warehouseName = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]{0,62}$`)
var warehouseFailure = core.Bad("无法读取数据库，请检查网络连接、证书、数据库类型、只读账号和授权视图")
var grantFailure = core.Bad("请使用仅有业务表 SELECT 权限的独立账号，ClickHouse 账号需设置 readonly=1")

func extractSQL(t config.PGTarget, in Input) (string, error) {
	if in.Kind != t.Kind() || in.Schema != "" && in.Schema != t.Database || !warehouseName.MatchString(in.Table) || !warehouseName.MatchString(t.Database) || len(in.Fields) > MaxColumns || in.CSV != "" {
		return "", core.Bad("请核对登记的数据库、表名和字段列表")
	}
	quote := func(s string) string { return string(rune(96)) + s + string(rune(96)) }
	cols := "*"
	if len(in.Fields) > 0 {
		fields := []string{}
		for _, s := range in.Fields {
			if !warehouseName.MatchString(s) || slices.Contains(fields, quote(s)) {
				return "", core.Bad("请检查字段名，不能重复或包含表达式")
			}
			fields = append(fields, quote(s))
		}
		cols = strings.Join(fields, ",")
	}
	return fmt.Sprintf("SELECT %s FROM %s.%s LIMIT %d", cols, quote(t.Database), quote(in.Table), MaxRows+1), nil
}
func readBusinessTable(ctx context.Context, alias config.Connection, in *Input) (Snapshot, error) {
	var empty Snapshot
	t := alias.Target
	if t.Validate() != nil || !slices.Contains([]string{"mysql", "mariadb", "clickhouse"}, t.Kind()) || alias.Login == "" || alias.Password == "" || !warehouseName.MatchString(t.Database) {
		return empty, core.Bad("请先登记有效的只读数据库连接")
	}
	ctx, stop := context.WithTimeout(ctx, 22*time.Second)
	defer stop()
	query := ""
	var err error
	if in != nil {
		query, err = extractSQL(t, *in)
		if err != nil {
			return empty, err
		}
	}
	var sink bounded
	w := csv.NewWriter(&sink)
	if t.Kind() == "clickhouse" {
		err = clickRead(ctx, alias, query, w)
	} else {
		err = mysqlRead(ctx, alias, query, w)
	}
	w.Flush()
	if sink.large {
		return empty, core.Bad("结果超过 16 MiB，请缩小业务视图")
	}
	if err != nil {
		return empty, err
	}
	if w.Error() != nil {
		return empty, warehouseFailure
	}
	if in == nil {
		return empty, nil
	}
	return Parse(sink.Bytes())
}
func validSelectGrant(raw, db string) (bool, bool) {
	s := strings.ToUpper(raw)
	if !strings.HasPrefix(s, "GRANT ") || strings.Contains(s, " WITH GRANT OPTION") {
		return false, false
	}
	privileges, rest, ok := strings.Cut(s[6:], " ON ")
	if !ok {
		return false, false
	}
	scope, _, ok := strings.Cut(rest, " TO ")
	if !ok {
		return false, false
	}
	if privileges == "USAGE" && scope == "*.*" {
		return true, false
	}
	if !strings.HasPrefix(strings.ReplaceAll(strings.ReplaceAll(scope, string(rune(96)), ""), "\\_", "_"), strings.ToUpper(db)+".") {
		return false, false
	}
	selectOK := false
	for _, item := range strings.Split(privileges, ",") {
		p := strings.TrimSpace(item)
		if p == "SELECT" {
			selectOK = true
		} else if p != "SHOW VIEW" {
			return false, false
		}
	}
	return true, selectOK
}
func mysqlRead(ctx context.Context, a config.Connection, q string, w *csv.Writer) error {
	t := a.Target
	c := mysql.NewConfig()
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	c.DBName = t.Database
	c.User = a.Login
	c.Passwd = a.Password
	c.DialFunc = netpolicy.DialContext
	if !t.AllowPlaintext {
		c.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: t.Host}
		c.DialFunc = netpolicy.DialServiceTLS
	}
	c.MultiStatements = false
	c.AllowAllFiles = false
	c.Timeout = 5 * time.Second
	c.ReadTimeout = 16 * time.Second
	c.WriteTimeout = 5 * time.Second
	c.MaxAllowedPacket = MaxBytes
	c.Params = map[string]string{"time_zone": "'+08:00'"}
	c.Logger = silentLogger{}
	driver, e := mysql.NewConnector(c)
	if e != nil {
		return warehouseFailure
	}
	db := sql.OpenDB(driver)
	db.SetMaxOpenConns(1)
	defer db.Close()
	conn, e := db.Conn(ctx)
	if e != nil {
		return warehouseFailure
	}
	defer conn.Close()
	tx, e := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return warehouseFailure
	}
	defer tx.Rollback()
	var version string
	if tx.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version) != nil || strings.Contains(strings.ToLower(version), "mariadb") != (t.Kind() == "mariadb") {
		return warehouseFailure
	}
	grants, e := tx.QueryContext(ctx, "SHOW GRANTS FOR CURRENT_USER")
	if e != nil {
		return grantFailure
	}
	defer grants.Close()
	allowed := false
	for grants.Next() {
		var g string
		if grants.Scan(&g) != nil {
			return grantFailure
		}
		ok, sel := validSelectGrant(g, t.Database)
		if !ok {
			return grantFailure
		}
		allowed = allowed || sel
	}
	if grants.Err() != nil || !allowed {
		return grantFailure
	}
	if q == "" {
		return nil
	}
	rows, e := tx.QueryContext(ctx, q)
	if e != nil {
		return warehouseFailure
	}
	defer rows.Close()
	cols, e := rows.Columns()
	if e != nil || len(cols) < 2 || len(cols) > MaxColumns || w.Write(cols) != nil {
		return warehouseFailure
	}
	cells := make([]sql.NullString, len(cols))
	ptr := make([]any, len(cols))
	values := make([]string, len(cols))
	for i := range cells {
		ptr[i] = &cells[i]
	}
	for rows.Next() {
		if rows.Scan(ptr...) != nil {
			return warehouseFailure
		}
		for i, s := range cells {
			values[i] = s.String
		}
		if w.Write(values) != nil {
			return warehouseFailure
		}
	}
	if rows.Err() != nil {
		return warehouseFailure
	}
	return nil
}

type silentLogger struct{}

func (silentLogger) Print(...any) {}

func clickRead(ctx context.Context, a config.Connection, q string, w *csv.Writer) error {
	t := a.Target
	scheme := "https"
	if t.AllowPlaintext {
		scheme = "http"
	}
	u := url.URL{Scheme: scheme, Host: net.JoinHostPort(t.Host, strconv.Itoa(t.Port)), Path: "/", RawQuery: url.Values{"database": {t.Database}}.Encode()}
	c := netpolicy.ServiceClient(16 * time.Second)
	defer c.CloseIdleConnections()
	request := func(statement string) (io.ReadCloser, error) {
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(statement))
		if e != nil {
			return nil, warehouseFailure
		}
		req.SetBasicAuth(a.Login, a.Password)
		req.Header.Set("Content-Type", "text/plain; charset=utf-8")
		res, e := c.Do(req)
		if e != nil {
			return nil, warehouseFailure
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			return nil, warehouseFailure
		}
		return res.Body, nil
	}
	check, e := request("SELECT getSetting('readonly') FORMAT TabSeparated")
	if e != nil {
		return e
	}
	b, e := io.ReadAll(io.LimitReader(check, 64))
	check.Close()
	if e != nil || strings.TrimSpace(string(b)) != "1" {
		return grantFailure
	}
	if q == "" {
		return nil
	}
	resp, e := request(q + " FORMAT JSONCompactEachRowWithNames")
	if e != nil {
		return e
	}
	defer resp.Close()
	return decodeCompact(resp, w)
}
func decodeCompact(body io.Reader, w *csv.Writer) error {
	src := &io.LimitedReader{R: body, N: MaxBytes*3 + 1}
	dec := json.NewDecoder(src)
	dec.UseNumber()
	var head []string
	if dec.Decode(&head) != nil || len(head) < 2 || len(head) > MaxColumns || w.Write(head) != nil {
		return warehouseFailure
	}
	for {
		var fields []any
		e := dec.Decode(&fields)
		if e == io.EOF && src.N > 0 {
			return nil
		}
		if e != nil || len(fields) != len(head) {
			return warehouseFailure
		}
		row := make([]string, len(fields))
		for i, v := range fields {
			switch x := v.(type) {
			case string:
				row[i] = x
			case json.Number:
				row[i] = x.String()
			case bool:
				row[i] = strconv.FormatBool(x)
			case nil:
			default:
				return core.Bad("仅支持标量字段，请用视图展开复杂类型")
			}
		}
		if w.Write(row) != nil {
			return warehouseFailure
		}
	}
}
