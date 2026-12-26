// Package data accepts two input formats and normalizes a bounded, immutable snapshot.
package data

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

const MaxBytes = 16 << 20
const MaxRows = 150000
const MaxColumns = 80

type Input struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind"`
	Alias  string   `json:"alias"`
	Schema string   `json:"schema"`
	Table  string   `json:"table"`
	Fields []string `json:"fields"`
	CSV    string   `json:"csv"`
}
type Snapshot struct {
	Columns []core.Column `json:"columns"`
	Sample  [][]string    `json:"sample"`
	Rows    int           `json:"rows"`
	Raw     []byte        `json:"-"`
}

func (in Input) Config() string { in.CSV = ""; return core.JSON(in) }
func FromConfig(s string) (Input, error) {
	var x Input
	e := json.Unmarshal([]byte(s), &x)
	return x, e
}
func (in Input) Read(ctx context.Context, s config.Services) (Snapshot, error) {
	if !core.Text(in.Name, 60) {
		return Snapshot{}, core.Bad("请输入数据源名称，最长 60 个字符")
	}
	switch in.Kind {
	case "csv":
		return Parse([]byte(in.CSV))
	case "postgres":
		if s.Sources[in.Alias].Target.Kind() != "postgres" {
			return Snapshot{}, core.Bad("连接类型与目标不匹配")
		}
		return in.postgres(ctx, s)
	case "mysql", "mariadb", "clickhouse":
		return readBusinessTable(ctx, s.Sources[in.Alias], &in)
	}
	return Snapshot{}, core.Bad("请选择 CSV 或已登记的数据库类型")
}

var number = regexp.MustCompile("^[+-]?[0-9]{1,19}([.][0-9]{1,8})?$")
var compactDayName = regexp.MustCompile(`(?i)(?:日期|年月日|业务日|统计日|账期|^(?:dt|ds|date|day)$|(?:^|_)(?:dt|date|day|ymd)$)`)

func dateOnly(v string) string {
	if len(v) == 8 {
		if t, e := time.Parse("20060102", v); e == nil {
			return t.Format(time.DateOnly)
		}
	}
	if len(v) == 10 {
		if _, e := time.Parse(time.DateOnly, v); e == nil {
			return v
		}
	}
	if len(v) > 10 {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05Z07", "2006-01-02 15:04:05.999999Z07:00", "2006-01-02 15:04:05"} {
			if t, e := time.ParseInLocation(layout, v, config.Shanghai); e == nil {
				return t.In(config.Shanghai).Format(time.DateOnly)
			}
		}
	}
	return ""
}
func Parse(raw []byte) (Snapshot, error) {
	var s Snapshot
	raw = bytes.TrimPrefix(raw, []byte{239, 187, 191})
	if len(raw) > MaxBytes || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return s, core.Bad("请使用不大于 16 MiB 的 UTF-8 CSV")
	}
	r := csv.NewReader(bytes.NewReader(raw))
	head, e := r.Read()
	if e != nil || len(head) < 2 || len(head) > MaxColumns {
		return s, core.Bad("首行需要 2 至 80 列字段名")
	}
	names := map[string]bool{}
	for i, h := range head {
		h = strings.TrimSpace(h)
		if !core.Text(h, 96) || names[h] {
			return s, core.Bad("字段名不能为空或重复")
		}
		names[h] = true
		s.Columns = append(s.Columns, core.Column{Key: fmt.Sprintf("c%d", i), Name: h})
	}
	for {
		row, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return s, core.Bad(fmt.Sprintf("第 %d 条数据格式错误，检查引号和列数", s.Rows+1))
		}
		s.Rows++
		if s.Rows > MaxRows {
			return s, core.Bad("单次快照超过 15 万行，请缩小只读视图范围")
		}
		for j, v := range row {
			if len(v) > 2048 {
				return s, core.Bad("单元格超过 2048 字节")
			}
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			c := &s.Columns[j]
			if c.Type == "text" {
				continue
			}
			kind := "text"
			if len(v) == 8 && compactDayName.MatchString(c.Name) && dateOnly(v) != "" {
				kind = "date"
			} else if number.MatchString(v) {
				kind = "number"
			} else if len(v) >= 10 && dateOnly(v) != "" {
				kind = "date"
			}
			if c.Type != "" && c.Type != kind {
				kind = "text"
			}
			c.Type = kind
		}
		if len(s.Sample) < 5 {
			s.Sample = append(s.Sample, row)
		}
	}
	if s.Rows == 0 {
		return s, core.Bad("数据源尚无记录")
	}
	hasDate := false
	for j, c := range s.Columns {
		if c.Type == "" {
			s.Columns[j].Type = "text"
		}
		if c.Type == "date" {
			hasDate = true
		}
	}
	if !hasDate {
		return s, core.Bad("需要日期列，支持 YYYY-MM-DD 或 ISO 时间。请先检查空值和异常格式")
	}
	s.Raw = raw
	return s, nil
}

// Encode maps untrusted headers and cells to fixed identifiers. A string prefix
// preserves leading zeroes and prevents DuckDB type inference on categorical data.
func Encode(s Snapshot, spec core.Spec) ([]byte, string, string, error) {
	if e := spec.Validate(s.Columns); e != nil {
		return nil, "", "", e
	}
	num := map[string]bool{}
	for _, m := range spec.Metrics {
		if m.Agg != "distinct" && m.Agg != "count" {
			num[m.Field] = true
			num[m.Denom] = true
		}
	}
	r := csv.NewReader(bytes.NewReader(s.Raw))
	head, e := r.Read()
	if e != nil || len(head) != len(s.Columns) {
		return nil, "", "", core.Bad("数据快照损坏")
	}
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	lo, hi := "", ""
	var day, dept int
	var unique []int
	var seen map[string]struct{}
	fields := []string{"event_time", "scope_dept", "business_day"}
	for i, c := range s.Columns {
		fields = append(fields, c.Key)
		if spec.Business != nil && slices.Contains(spec.Business.UniqueBy, c.Key) {
			unique = append(unique, i)
		}
		if c.Key == spec.Date {
			day = i
		}
		if c.Key == spec.Dept {
			dept = i
		}
	}
	if len(unique) > 0 {
		seen = make(map[string]struct{})
	}
	if num[spec.Dept] {
		return nil, "", "", core.Bad("部门列不能参与算术运算")
	}
	_ = w.Write(fields)
	for n := 1; ; n++ {
		cells, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, "", "", core.Bad("数据快照格式错误")
		}
		dt := dateOnly(strings.TrimSpace(cells[day]))
		scope := strings.TrimSpace(cells[dept])
		if dt == "" || scope == "*" || !core.Text(scope, 48) {
			return nil, "", "", core.Bad(fmt.Sprintf("第 %d 条记录日期或部门无效", n))
		}
		if seen != nil {
			var key strings.Builder
			for _, idx := range unique {
				value := strings.TrimSpace(cells[idx])
				if idx == day {
					value = dt
				}
				if value == "" {
					return nil, "", "", core.Bad(fmt.Sprintf("第 %d 条记录的唯一性检查字段为空，请复核数据粒度", n))
				}
				key.WriteString(value)
				key.WriteByte(0) // NUL is rejected by Parse.
			}
			if _, ok := seen[key.String()]; ok {
				return nil, "", "", core.Bad(fmt.Sprintf("第 %d 条记录重复，请复核唯一性检查列和上游汇总", n))
			}
			seen[key.String()] = struct{}{}
		}
		if lo == "" || dt < lo {
			lo = dt
		}
		if dt > hi {
			hi = dt
		}
		rec := []string{dt + " 00:00:00", "D" + scope, "T" + dt}
		for i, v := range cells {
			v = strings.TrimSpace(v)
			if num[s.Columns[i].Key] {
				if v != "" && !number.MatchString(v) {
					return nil, "", "", core.Bad(fmt.Sprintf("第 %d 条记录包含无效数字", n))
				}
			}
			if v != "" {
				v = "S" + v
			}
			rec = append(rec, v)
		}
		if e = w.Write(rec); e != nil {
			return nil, "", "", e
		}
		if out.Len() > 48<<20 {
			return nil, "", "", core.Bad("规范化结果超过 48 MiB")
		}
	}
	w.Flush()
	return out.Bytes(), lo, hi, w.Error()
}

func (in Input) postgres(ctx context.Context, s config.Services) (Snapshot, error) {
	zero := Snapshot{}
	alias, ok := s.Sources[in.Alias]
	if !ok || !core.Text(in.Schema, 63) || !core.Text(in.Table, 63) || strings.HasPrefix(strings.ToLower(in.Schema), "pg_") || strings.EqualFold(in.Schema, "information_schema") {
		return zero, core.Bad("请选择已登记连接并填写有效的业务表或视图")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	conn, e := connectPG(ctx, alias)
	if e != nil {
		return zero, e
	}
	defer conn.Close(context.Background())
	tx, e := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if e != nil {
		return zero, core.Bad("无法开始只读事务")
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, "SET LOCAL statement_timeout='15s'"); e != nil {
		return zero, e
	}
	selectList := "*"
	if len(in.Fields) > MaxColumns {
		return zero, core.Bad("字段不能超过 80 个")
	}
	if len(in.Fields) > 0 {
		var quoted []string
		for _, name := range in.Fields {
			if !core.Text(name, 96) {
				return zero, core.Bad("字段名无效")
			}
			quoted = append(quoted, pgx.Identifier{name}.Sanitize())
		}
		selectList = strings.Join(quoted, ",")
	}
	// PostgreSQL native COPY text formatting keeps NUMERIC values precise and quotes CSV.
	sql := fmt.Sprintf("COPY (SELECT %s FROM %s LIMIT %d) TO STDOUT WITH (FORMAT CSV, HEADER)", selectList, pgx.Identifier{in.Schema, in.Table}.Sanitize(), MaxRows+1)
	var sink bounded
	if _, e = tx.Conn().PgConn().CopyTo(ctx, &sink, sql); e != nil {
		if sink.large {
			return zero, core.Bad("结果超过 16 MiB，请缩小业务视图")
		}
		return zero, core.Bad("取数失败，请检查视图、字段、超时和只读账号授权")
	}
	return Parse(sink.Bytes())
}

type bounded struct {
	bytes.Buffer
	large bool
}

func (b *bounded) Write(p []byte) (int, error) {
	if b.Len()+len(p) > MaxBytes {
		b.large = true
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}
