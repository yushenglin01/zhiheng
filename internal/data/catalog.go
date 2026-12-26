package data

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"slices"
	"strings"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

// CatalogRequest never accepts an address, credentials, or a user expression.
// A blank Table lists relations. Otherwise only that relation's columns return.
type CatalogRequest struct {
	Kind   string `json:"kind"`
	Alias  string `json:"alias"`
	Schema string `json:"schema"`
	Table  string `json:"table"`
}
type CatalogEntry struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Comment   string `json:"comment,omitempty"`
	KeyRole   string `json:"keyRole,omitempty"`
	Reference string `json:"reference,omitempty"`
}
type CatalogPage struct {
	Entries []CatalogEntry `json:"entries"`
	Limited bool           `json:"limited"`
}

const relationSQL = `SELECT c.relname,CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized view' ELSE 'table' END,
 left(coalesce(pg_catalog.obj_description(c.oid,'pg_class'),''),160),'',''
 FROM pg_catalog.pg_class c
 JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname=$1 AND c.relkind IN ('r','p','v','m') AND pg_catalog.has_schema_privilege(n.oid,'USAGE')
 AND pg_catalog.has_table_privilege(c.oid,'SELECT')
 ORDER BY c.relname LIMIT 201`
const columnSQL = `SELECT a.attname,pg_catalog.format_type(a.atttypid,a.atttypmod),
 left(coalesce(pg_catalog.col_description(c.oid,a.attnum),''),160),
 CASE WHEN EXISTS(SELECT 1 FROM pg_catalog.pg_constraint pk WHERE pk.conrelid=c.oid AND pk.contype='p' AND a.attnum=ANY(pk.conkey)) THEN 'primary' ELSE '' END,
 coalesce((SELECT t.relname||'.'||b.attname FROM pg_catalog.pg_constraint fk
 JOIN pg_catalog.pg_class t ON t.oid=fk.confrelid AND t.relnamespace=n.oid
 JOIN pg_catalog.pg_attribute b ON b.attrelid=t.oid AND b.attnum=fk.confkey[array_position(fk.conkey,a.attnum)]
 WHERE fk.conrelid=c.oid AND fk.contype='f' AND a.attnum=ANY(fk.conkey)
 AND pg_catalog.has_table_privilege(t.oid,'SELECT') ORDER BY fk.oid LIMIT 1),'')
 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid
 WHERE n.nspname=$1 AND c.relname=$2 AND a.attnum>0 AND NOT a.attisdropped
 AND c.relkind IN ('r','p','v','m') AND pg_catalog.has_schema_privilege(n.oid,'USAGE')
 AND pg_catalog.has_table_privilege(c.oid,'SELECT') ORDER BY a.attnum LIMIT 201`

func (p *CatalogPage) add(c CatalogEntry) {
	if len(p.Entries) >= 200 {
		p.Limited = true
		return
	}
	if !core.Text(c.Name, 96) {
		return
	}
	c.Comment = strings.Join(strings.Fields(c.Comment), " ")
	if !core.Text(c.Comment, 160) {
		c.Comment = ""
	}
	if !core.Text(c.Type, 160) {
		c.Type = "other"
	}
	if !core.Text(c.Reference, 192) {
		c.Reference = ""
	}
	p.Entries = append(p.Entries, c)
}
func Catalog(ctx context.Context, a config.Connection, req CatalogRequest) (CatalogPage, error) {
	p := CatalogPage{Entries: []CatalogEntry{}}
	if req.Kind != a.Target.Kind() || !core.Text(req.Schema, 63) || req.Table != "" && !core.Text(req.Table, 63) {
		return p, core.Bad("请检查连接类型和库表名称")
	}
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	if req.Kind == "postgres" {
		if strings.HasPrefix(strings.ToLower(req.Schema), "pg_") || strings.EqualFold(req.Schema, "information_schema") {
			return p, core.Bad("请选择业务 Schema")
		}
		conn, e := connectPG(ctx, a)
		if e != nil {
			return p, e
		}
		defer conn.Close(context.Background())
		query, args := relationSQL, []any{req.Schema}
		if req.Table != "" {
			query = columnSQL
			args = append(args, req.Table)
		}
		rows, e := conn.Query(ctx, query, args...)
		if e != nil {
			return p, warehouseFailure
		}
		defer rows.Close()
		for rows.Next() {
			var c CatalogEntry
			if rows.Scan(&c.Name, &c.Type, &c.Comment, &c.KeyRole, &c.Reference) != nil {
				return p, warehouseFailure
			}
			p.add(c)
		}
		if rows.Err() != nil {
			return p, warehouseFailure
		}
		return p, nil
	}
	q, e := warehouseCatalogSQL(a.Target, req)
	if e != nil {
		return p, e
	}
	if a.Login == "" || a.Password == "" {
		return p, grantFailure
	}
	var sink bounded
	writer := csv.NewWriter(&sink)
	// Reuse the same network, TLS, read-only and grant checks as extraction.
	if req.Kind == "clickhouse" {
		e = clickRead(ctx, a, q, writer)
	} else {
		e = mysqlRead(ctx, a, q, writer)
	}
	if e != nil {
		return p, e
	}
	writer.Flush()
	if writer.Error() != nil || sink.large {
		return p, warehouseFailure
	}
	records, e := csv.NewReader(bytes.NewReader(sink.Bytes())).ReadAll()
	if e != nil || len(records) < 1 || len(records[0]) != 5 {
		return p, warehouseFailure
	}
	for _, r := range records[1:] {
		if !warehouseName.MatchString(r[0]) {
			continue
		}
		p.add(CatalogEntry{r[0], r[1], r[2], r[3], r[4]})
	}
	return p, nil
}

func warehouseCatalogSQL(t config.PGTarget, req CatalogRequest) (string, error) {
	if t.Validate() != nil || t.Kind() != req.Kind || t.Database != req.Schema || !warehouseName.MatchString(t.Database) ||
		req.Table != "" && !warehouseName.MatchString(req.Table) || !slices.Contains([]string{"mysql", "mariadb", "clickhouse"}, req.Kind) {
		return "", core.Bad("请核对登记的数据库和表名")
	}
	// Both substitutions are restricted to identifier letters, digits and
	// underscores above. Never interpolate a free-form pattern or comment.
	if req.Kind == "clickhouse" {
		if req.Table == "" {
			return fmt.Sprintf(`SELECT name, engine, leftUTF8(comment,160), '' AS key_role, '' AS ref
              FROM system.tables WHERE database='%s' AND is_temporary=0 ORDER BY name LIMIT 201`, t.Database), nil
		}
		return fmt.Sprintf(`SELECT name, type, leftUTF8(comment,160),
          multiIf(is_in_primary_key=1,'index',is_in_sorting_key=1,'sorting','') AS key_role, '' AS ref
          FROM system.columns WHERE database='%s' AND table='%s' ORDER BY position LIMIT 201`, t.Database, req.Table), nil
	}
	if req.Table == "" {
		return fmt.Sprintf(`SELECT TABLE_NAME,TABLE_TYPE,LEFT(TABLE_COMMENT,160),'' AS key_role,'' AS ref
            FROM information_schema.TABLES WHERE TABLE_SCHEMA='%s' ORDER BY TABLE_NAME LIMIT 201`, t.Database), nil
	}
	return fmt.Sprintf(`SELECT c.COLUMN_NAME,c.DATA_TYPE,LEFT(c.COLUMN_COMMENT,160),
        CASE WHEN c.COLUMN_KEY='PRI' THEN 'primary' ELSE '' END,
        COALESCE((SELECT CONCAT(k.REFERENCED_TABLE_NAME,'.',k.REFERENCED_COLUMN_NAME)
          FROM information_schema.KEY_COLUMN_USAGE k
          JOIN information_schema.TABLES t ON t.TABLE_SCHEMA=k.REFERENCED_TABLE_SCHEMA AND t.TABLE_NAME=k.REFERENCED_TABLE_NAME
          WHERE k.TABLE_SCHEMA=c.TABLE_SCHEMA AND k.TABLE_NAME=c.TABLE_NAME AND k.COLUMN_NAME=c.COLUMN_NAME
          AND k.REFERENCED_TABLE_SCHEMA=c.TABLE_SCHEMA LIMIT 1),'') AS ref
        FROM information_schema.COLUMNS c WHERE c.TABLE_SCHEMA='%s' AND c.TABLE_NAME='%s' ORDER BY c.ORDINAL_POSITION LIMIT 201`, t.Database, req.Table), nil
}
