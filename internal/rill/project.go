package rill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"zhiheng/internal/core"
)

type obj = map[string]any

func formula(m core.Metric) string {
	// Field keys are validated by Spec.Validate. Compare the UTF-8 bytes of
	// the value so neither SQL syntax nor template syntax reaches Rill.
	conditional := func(expr string) string {
		if m.WhereField == "" {
			return expr
		}
		return fmt.Sprintf("CASE WHEN hex(%s) = '%X' THEN %s END", m.WhereField, m.WhereValue, expr)
	}
	f := conditional("n_" + m.Field)
	g := conditional("n_" + m.Denom)
	var expression string
	switch m.Agg {
	case "count":
		if m.WhereField != "" {
			return "count(" + conditional("1") + ")"
		}
		return "count(*)"
	case "distinct":
		return "count(distinct " + conditional(m.Field) + ")"
	case "ratio":
		scale := ""
		if m.Unit == "%" {
			scale = "100.0 * "
		}
		return scale + "sum(" + f + ") / nullif(sum(" + g + "),0)"
	case "difference":
		expression = "sum(" + f + ") - sum(" + g + ")"
	default:
		expression = m.Agg + "(" + f + ")"
	}
	if m.Divisor > 1 {
		return fmt.Sprintf("(%s) / %d", expression, m.Divisor)
	}
	return expression
}

// Compile is a one-way translation of a verified schema. Neither UI nor LLM can submit SQL.
func Compile(s core.Spec, cols []core.Column, url string) (map[string][]byte, error) {
	if e := s.Validate(cols); e != nil {
		return nil, e
	}
	colsSQL := []string{"CAST(event_time AS TIMESTAMP) AS event_time", "scope_dept", "substr(business_day,2) AS business_day"}
	for _, c := range cols {
		colsSQL = append(colsSQL, fmt.Sprintf("substr(cast(%s as varchar),2) AS %s", c.Key, c.Key))
		if c.Type == "number" {
			colsSQL = append(colsSQL, fmt.Sprintf("CAST(substr(cast(%s as varchar),2) AS DECIMAL(28,8)) AS n_%s", c.Key, c.Key))
		}
	}
	dim := []obj{{"name": "business_day", "column": "business_day", "display_name": "业务日期"}}
	var meas, excl []obj
	var keys []string
	for _, d := range s.Dimensions {
		dim = append(dim, obj{"name": d.Key, "column": d.Key, "display_name": d.Name})
		keys = append(keys, d.Key)
	}
	for _, m := range s.Metrics {
		meas = append(meas, obj{"name": m.Key, "display_name": m.Name, "expression": formula(m)})
		keys = append(keys, m.Key)
	}
	access := "{{ as_sql_string .user.zh_role }} IN ('member','manager','admin') AND {{ as_sql_string .user.zh_dept }} <> ''"
	rowScope := "({{ as_sql_string .user.zh_all }} = 'true' OR strpos({{ as_sql_string .user.zh_depts }}, '|' || hex(scope_dept) || '|') > 0"
	if s.Owner != "" {
		rowScope += " OR ({{ as_sql_string .user.zh_self }} = 'true' AND " + s.Owner + " = {{ as_sql_string .user.zh_login }})"
	}
	rowScope += ")"
	switch s.Audience {
	case "admin":
		access = "{{ as_sql_string .user.zh_role }} = 'admin'"
	case "selected":
		// Encode literals so names cannot become SQL, template code or identifiers.
		names := make([]string, 0, len(s.Departments))
		for _, d := range s.Departments {
			names = append(names, fmt.Sprintf("'%X'", "D"+d))
		}
		rowScope += " AND hex(scope_dept) IN (" + strings.Join(names, ",") + ")"
	}
	security := obj{"access": access, "row_filter": "({{ as_sql_string .user.zh_role }} = 'admin' OR (" + rowScope + "))"}
	// Field keys have already passed the strict identifier allowlist.
	// The signed token only contains the fields of this authorized query.
	for _, key := range keys {
		excl = append(excl, obj{"if": "{{ as_sql_string .user.zh_role }} != 'admin' AND {{ as_sql_string .user.zh_fields }} NOT LIKE '%|" + strings.ReplaceAll(key, "_", "!_") + "|%' ESCAPE '!'", "names": []string{key}})
	}
	if len(excl) > 0 {
		security["exclude"] = excl
	}
	// The aggregation-only link view is never part of Explore. Only a
	// server-bound request for a validated grain can access its scope keys.
	linkSecurity := obj{"access": "(" + access + ") AND strpos({{ as_sql_string .user.zh_fields }}, '|scope_dept|') > 0", "row_filter": security["row_filter"], "exclude": excl}
	linkDim := append(dim, obj{"name": "scope_dept", "column": "scope_dept", "display_name": "关联范围"})
	linkMeasures := append(meas, obj{"name": "__zh_rows", "expression": "count(*)", "display_name": "关联行数"})
	defs := map[string]obj{
		"rill.yaml":                  {"compiler": "rillv1", "display_name": "知衡", "olap_connector": "duckdb"},
		"connectors/duckdb.yaml":     {"type": "connector", "driver": "duckdb"},
		"models/zh_input.yaml":       {"type": "model", "connector": "https", "materialize": true, "path": url},
		"models/zh_fact.yaml":        {"type": "model", "connector": "duckdb", "sql": "SELECT " + strings.Join(colsSQL, ", ") + " FROM zh_input"},
		"metrics/zh_view.yaml":       {"type": "metrics_view", "model": "zh_fact", "timeseries": "event_time", "dimensions": dim, "measures": meas, "security": security},
		"metrics/zh_link.yaml":       {"type": "metrics_view", "model": "zh_fact", "timeseries": "event_time", "dimensions": linkDim, "measures": linkMeasures, "security": linkSecurity},
		"dashboards/zh_explore.yaml": {"type": "explore", "metrics_view": "zh_view", "display_name": "指标探索", "dimensions": "*", "measures": "*", "security": obj{"access": access}},
	}
	out := map[string][]byte{}
	for k, v := range defs {
		b, e := yaml.Marshal(v)
		if e != nil {
			return nil, e
		}
		out[k] = b
	}
	return out, nil
}
func materialize(parent, id string, files map[string][]byte) (string, error) {
	path := filepath.Join(parent, id)
	if err := os.MkdirAll(parent, 0750); err != nil {
		return "", err
	}
	tmp, e := os.MkdirTemp(parent, ".candidate-")
	if e != nil {
		return "", e
	}
	defer os.RemoveAll(tmp)
	for name, b := range files {
		p := filepath.Join(tmp, name)
		if e = os.MkdirAll(filepath.Dir(p), 0750); e != nil {
			return "", e
		}
		if e = os.WriteFile(p, b, 0640); e != nil {
			return "", e
		}
	}
	if _, e = os.Stat(path); e == nil {
		// Rebuild after restart with a rotated source endpoint. Files are immutable within this process.
		for name, b := range files {
			p := filepath.Join(tmp, name)
			if e = os.MkdirAll(filepath.Dir(filepath.Join(path, name)), 0750); e != nil {
				return "", e
			}
			if e = os.WriteFile(p, b, 0640); e != nil {
				return "", e
			}
			if e = os.Rename(p, filepath.Join(path, name)); e != nil {
				return "", e
			}
		}
		return path, nil
	}
	return path, os.Rename(tmp, path)
}
