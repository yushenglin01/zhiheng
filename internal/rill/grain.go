package rill

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"zhiheng/internal/core"
)

// Grain reads only grouped, authorized facts. Neither the scope key nor the
// internal count is a public metric. The extra field claim is request-local.
func (r *Client) Grain(ctx context.Context, rid int64, actor core.Actor, p core.Plan, fields []string) ([]core.Row, error) {
	return r.grouped(ctx, rid, actor, p, fields, false)
}

// Lookup reads an entire authorized dimension snapshot without a date filter.
// Only keys, labels, department and the private row count may be returned.
func (r *Client) Lookup(ctx context.Context, rid int64, actor core.Actor, p core.Plan, fields []string) ([]core.Row, error) {
	if len(fields) < 2 || p.FilterBy != "" {
		return nil, core.Denied
	}
	return r.grouped(ctx, rid, actor, p, fields, true)
}

func (r *Client) grouped(ctx context.Context, rid int64, actor core.Actor, p core.Plan, fields []string, lookup bool) ([]core.Row, error) {
	if actor.Filter == nil || actor.Filter.Empty() || !actor.Can("bi:pivot:execute") || len(fields) > 6 || len(p.Metrics) == 0 || len(p.Metrics) > 8 || p.Group != "" {
		return nil, core.Denied
	}
	scope := *actor.Filter
	dims := []obj{{"name": "business_day"}, {"name": "scope_dept"}}
	if lookup {
		dims = dims[1:]
	}
	for i, k := range fields {
		if !core.FieldKey.MatchString(k) || slices.Contains(fields[:i], k) || !slices.Contains(scope.Fields, k) {
			return nil, core.Denied
		}
		dims = append(dims, obj{"name": k})
	}
	measures := []obj{{"name": "__zh_rows"}}
	for _, k := range p.Metrics {
		if !core.MetricKey.MatchString(k) || !slices.Contains(scope.Fields, k) {
			return nil, core.Denied
		}
		if !lookup {
			measures = append(measures, obj{"name": k})
		}
	}
	end, e := time.Parse(time.DateOnly, p.To)
	if e != nil {
		return nil, core.Bad("日期无效")
	}
	// This runtime rejects a request limit above 10000. Reserve the last
	// returned row as a truncation sentinel, never silently drop a group.
	const limit = 9999
	req := obj{"dimensions": dims, "measures": measures, "limit": limit + 1}
	if !lookup {
		req["timeRange"] = obj{"start": p.From + "T00:00:00Z", "end": end.AddDate(0, 0, 1).Format(time.RFC3339)}
	}
	if p.FilterBy != "" {
		if !slices.Contains(fields, p.FilterBy) || !core.Text(p.FilterValue, 120) {
			return nil, core.Denied
		}
		req["where"] = obj{"cond": obj{"op": "OPERATION_EQ", "exprs": []obj{{"ident": p.FilterBy}, {"val": p.FilterValue}}}}
	}
	scope.Fields = slices.Clone(fields)
	if !lookup {
		scope.Fields = append(scope.Fields, p.Metrics...)
	}
	scope.Fields = append(scope.Fields, "scope_dept")
	actor.Filter = &scope
	var response struct {
		Data []core.Row `json:"data"`
	}
	id := r.instance(rid)
	if _, e = r.call(ctx, "instances/"+id+"/queries/metrics-views/zh_link/aggregation", id, &actor, req, &response); e != nil {
		return nil, e
	}
	if len(response.Data) > limit {
		return nil, core.Bad("单表关联键达到 10000 组，请缩短日期、筛选或减少关联列")
	}
	for i, row := range response.Data {
		projected := core.Row{}
		for _, d := range dims {
			k := d["name"].(string)
			projected[k] = row[k]
		}
		for _, m := range measures {
			k := m["name"].(string)
			v, ok := row[k]
			if !ok {
				return nil, core.EngineDown
			}
			if v == nil && k != "__zh_rows" {
				projected[k] = nil
				continue
			}
			var raw string
			switch x := v.(type) {
			case json.Number:
				raw = string(x)
			case string:
				raw = x
			default:
				return nil, core.EngineDown
			}
			if len(raw) > 80 || !json.Valid([]byte(raw)) {
				return nil, core.EngineDown
			}
			if _, err := strconv.ParseFloat(raw, 64); err != nil {
				return nil, core.EngineDown
			}
			projected[k] = json.Number(raw)
		}
		response.Data[i] = projected
	}
	return response.Data, nil
}
