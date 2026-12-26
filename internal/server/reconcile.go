package server

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
)

type historyColumn struct {
	Index  int    `json:"index"`
	Metric string `json:"metric"`
}
type historyRequest struct {
	Version     int64           `json:"version"`
	Filename    string          `json:"filename"`
	File        []byte          `json:"file"`
	Preview     bool            `json:"preview"`
	AutoSheet   bool            `json:"autoSheet"`
	HeaderRow   int             `json:"headerRow"`
	Sheet       int             `json:"sheet"`
	Group       string          `json:"group"`
	GroupColumn int             `json:"groupColumn"`
	From        string          `json:"from"`
	To          string          `json:"to"`
	Columns     []historyColumn `json:"columns"`
}

type difference struct {
	Group    string `json:"group"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}
type historyMatch struct {
	Metric      string       `json:"metric"`
	Differences int          `json:"differences"`
	Examples    []difference `json:"examples,omitempty"`
	unit        string
	missing     int
	gap         *big.Rat
}

// Compare the residual only for like units, after the number of discrepant
// rows. A missing value cannot win a tie against a measured residual.
func (m historyMatch) closer(other historyMatch) bool {
	if other.Metric == "" || m.Differences != other.Differences {
		return other.Metric == "" || m.Differences < other.Differences
	}
	if m.missing != other.missing {
		return m.missing < other.missing
	}
	return m.unit == other.unit && m.gap.Cmp(other.gap) < 0
}

type historyFinding struct {
	Header     string       `json:"header"`
	Status     string       `json:"status"`
	Candidates []string     `json:"candidates"`
	Best       historyMatch `json:"best"`
}

var historicalAmount = regexp.MustCompile(`^[+-]?(?:[0-9]{1,26}|[0-9]{1,3}(?:,[0-9]{3}){1,8})(?:\.[0-9]{1,16})?$`)

func expectedAmount(raw string) (*big.Rat, int, bool, error) {
	pct := strings.HasSuffix(raw, "%") || strings.HasSuffix(raw, "％")
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(raw, "%"), "％"))
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "¥"), "￥"))
	if !historicalAmount.MatchString(s) {
		return nil, 0, false, core.Bad("历史金额包含空值或非数字，请检查列映射，缺失数据不能当作 0")
	}
	decimal := strings.ReplaceAll(s, ",", "")
	n, ok := new(big.Rat).SetString(decimal)
	if !ok {
		return nil, 0, false, core.Bad("历史金额格式无效")
	}
	_, places, _ := strings.Cut(decimal, ".")
	return n, min(8, max(2, len(places))), pct, nil
}

func historicalGroup(v string, dates, mac bool) (string, error) {
	if v == "合计" || v == "总计" || strings.EqualFold(v, "total") {
		return "", nil
	}
	if !core.Text(v, 256) {
		return "", core.Bad("历史报表分组不能为空，单个分组最多 256 字")
	}
	if !dates {
		return v, nil
	}
	for _, layout := range []string{time.DateOnly, "20060102", "2006/1/2", "2006-1-2"} {
		if dt, e := time.Parse(layout, v); e == nil {
			return dt.Format(time.DateOnly), nil
		}
	}
	// Excel's default epoch includes its historical 1900 leap-year anomaly.
	if code, e := strconv.Atoi(v); e == nil && code >= 61 && code < 2957000 {
		epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		if mac {
			epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		return epoch.AddDate(0, 0, code).Format(time.DateOnly), nil
	}
	return "", core.Bad("历史日期无法识别，请使用 YYYY-MM-DD 或 Excel 日期")
}

type expectedValue struct {
	Amount    *big.Rat
	Precision int
	Percent   bool
}
type historyInput struct {
	Groups []string
	Values [][]expectedValue
	Total  bool
}

func readExpected(t office.HistoryTable, req historyRequest) (historyInput, error) {
	var out historyInput
	if len(req.Columns) < 1 || len(req.Columns) > 12 || req.Group == "" && len(t.Rows) != 1 {
		return out, core.Bad("请选择 1 至 12 个数值列。多行对账需指定对应分组")
	}
	seen := map[int]bool{}
	if req.Group != "" {
		if req.GroupColumn < 0 || req.GroupColumn >= len(t.Header) {
			return out, core.Bad("请选择历史表的分组列")
		}
		seen[req.GroupColumn] = true
	}
	for _, c := range req.Columns {
		if c.Index < 0 || c.Index >= len(t.Header) || seen[c.Index] {
			return out, core.Bad("对账列无效或重复")
		}
		seen[c.Index] = true
		out.Values = append(out.Values, []expectedValue{})
	}
	keys := map[string]bool{}
	for _, row := range t.Rows {
		key := ""
		if req.Group != "" {
			var err error
			key, err = historicalGroup(row[req.GroupColumn], req.Group == "day", t.Date1904)
			if err != nil {
				return out, err
			}
		}
		if keys[key] {
			return out, core.Bad("历史报表分组重复，请按相同粒度汇总后对账")
		}
		keys[key] = true
		if key == "" {
			out.Total = true
		}
		out.Groups = append(out.Groups, key)
		for j, c := range req.Columns {
			val, scale, pct, e := expectedAmount(row[c.Index])
			if e != nil {
				return out, e
			}
			out.Values[j] = append(out.Values[j], expectedValue{val, scale, pct})
		}
	}
	return out, nil
}

func compareHistory(t office.HistoryTable, req historyRequest, expected historyInput, actual map[string]core.Row, metrics []core.Metric) ([]historyFinding, error) {
	var findings []historyFinding
	// The two key sets must coincide. Matching totals alone can otherwise
	// conceal missing departments, extra channels or stale periods.
	if !expected.Total {
		delete(actual, "")
	}
	if len(expected.Groups) != len(actual) {
		return nil, core.Bad(fmt.Sprintf("分组数量不符，历史表 %d 行，Rill %d 行。请核对日期、权限和分组", len(expected.Groups), len(actual)))
	}
	for _, k := range expected.Groups {
		if actual[k] == nil {
			return nil, core.Bad("历史表和当前查询的分组值不一致，请核对名称、日期和筛选范围")
		}
	}
	for j, c := range req.Columns {
		item := historyFinding{Header: t.Header[c.Index], Status: "difference", Candidates: []string{}}
		var labeled []string
		var matches []historyMatch
		for _, m := range metrics {
			header := strings.TrimSuffix(strings.TrimSuffix(item.Header, "（"+m.Unit+"）"), "("+m.Unit+")")
			if strings.EqualFold(header, m.Name) || header == m.Key || slices.ContainsFunc(core.Aliases(m.Aliases), func(alias string) bool { return strings.EqualFold(alias, header) }) {
				labeled = append(labeled, m.Key)
			}
			result := historyMatch{Metric: m.Key, unit: m.Unit, gap: new(big.Rat)}
			for i, k := range expected.Groups {
				val := expected.Values[j][i]
				y := reportNumber(actual[k][m.Key])
				if y != nil && (!val.Percent || m.Unit == "%") && val.Amount.FloatString(val.Precision) == y.FloatString(val.Precision) {
					continue
				}
				result.Differences++
				if y == nil || val.Percent && m.Unit != "%" {
					result.missing++
				} else {
					gap := new(big.Rat).Sub(val.Amount, y)
					result.gap.Add(result.gap, gap.Abs(gap))
				}
				if len(result.Examples) < 3 {
					group := k
					if group == "" {
						group = "合计"
					}
					live := "—"
					if y != nil {
						live = y.FloatString(val.Precision) + m.Unit
					}
					result.Examples = append(result.Examples, difference{group, t.Rows[i][c.Index], live})
				}
			}
			if result.Differences == 0 {
				item.Candidates = append(item.Candidates, m.Key)
			}
			matches = append(matches, result)
		}
		// An explicitly selected metric, or a single recognized column
		// name, may never be silently replaced by a numerically closer one.
		preferred := c.Metric
		if preferred == "" && len(labeled) == 1 {
			preferred = labeled[0]
		}
		for _, m := range matches {
			if preferred != "" && m.Metric != preferred {
				continue
			}
			if preferred == "" && len(labeled) > 1 && !slices.Contains(labeled, m.Metric) && m.Differences != 0 {
				continue
			}
			if m.closer(item.Best) {
				item.Best = m
			}
		}
		if item.Best.Metric == "" {
			return nil, core.Denied
		}
		if item.Best.Differences == 0 {
			item.Status = "match"
			if c.Metric == "" && len(item.Candidates) > 1 {
				item.Status = "ambiguous"
			}
			if c.Metric == "" && len(labeled) > 1 && !slices.Contains(labeled, item.Best.Metric) {
				item.Status = "review"
			}
		}
		findings = append(findings, item)
	}
	return findings, nil
}

func (a *App) reconcile(r *request) (any, error) {
	if r.Token != nil || !r.Actor.MayManage(r.ID(), "data:metric:security") {
		return nil, core.Denied
	}
	actor, e := biIdentity(r.Actor, "bi:query:execute", "data:metric:security")
	if e != nil {
		return nil, e
	}
	if !a.limiter.Take("reconcile:"+actor.Login, 25, time.Minute) {
		return nil, core.Fail(429, "历史报表对账过于频繁")
	}
	var req historyRequest
	if e = r.BindJSON(&req); e != nil {
		return nil, e
	}
	v, e := loadActive(r.DB, r.ID(), actor)
	if e != nil {
		return nil, e
	}
	if v.release.ID != req.Version {
		return nil, core.Conflict
	}
	table, e := office.ReadHistory(req.Filename, req.File, req.Sheet, req.HeaderRow)
	// Our overview contains narrative sections. Open its first rectangular
	// table on first upload without a second transfer of the same workbook.
	if req.Preview && req.AutoSheet && req.Sheet == 0 && len(table.Sheets) > 1 && table.Sheets[0] == "报表概览" && strings.HasPrefix(table.Sheets[1], "01 本期 · ") {
		req.Sheet = 1
		table, e = office.ReadHistory(req.Filename, req.File, req.Sheet, req.HeaderRow)
	}
	if req.Preview && len(table.Sheets) > 0 {
		if e != nil {
			return obj{"sheets": table.Sheets, "sheet": req.Sheet, "error": e.Error()}, nil
		}
		return obj{"sheets": table.Sheets, "sheet": req.Sheet, "header": table.Header, "count": len(table.Rows), "sample": table.Rows[:min(4, len(table.Rows))], "cached": table.Cached}, nil
	}
	if e != nil {
		return nil, e
	}
	expected, e := readExpected(table, req)
	if e != nil {
		return nil, e
	}
	actual := map[string]core.Row{}
	var previous *core.RowFilter
	for batch := range slices.Chunk(v.spec.Metrics, 8) {
		p := core.Plan{Source: v.source.ID, Group: req.Group, From: req.From, To: req.To}
		for _, m := range batch {
			p.Metrics = append(p.Metrics, m.Key)
		}
		scoped, err := v.raw.Bind(actor, p, "")
		if err != nil {
			return nil, err
		}
		if previous != nil && !sameRows(previous, scoped.Filter) {
			return nil, core.Denied
		}
		previous = scoped.Filter
		out, err := a.execute(r.Ctx(), actor, p, req.Version)
		if err != nil {
			return nil, err
		}
		if out.Limited {
			return nil, core.Bad("对账超过 500 组，请缩小范围")
		}
		merge := func(k string, r core.Row) {
			if actual[k] == nil {
				actual[k] = core.Row{}
			}
			for _, m := range batch {
				actual[k][m.Key] = r[m.Key]
			}
		}
		merge("", out.Total)
		if req.Group != "" {
			seen := map[string]bool{}
			for _, row := range out.Rows {
				label, ok := row[req.Group].(string)
				if !ok || label == "" || seen[label] {
					return nil, core.Bad("实际分组为空或重复，无法对账")
				}
				seen[label] = true
				merge(label, row)
			}
		}
	}
	findings, e := compareHistory(table, req, expected, actual, v.spec.Metrics)
	if e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "source.reconcile", fmt.Sprintf("%s v%d · %d 行 · %d 列", v.source.Name, req.Version, len(table.Rows), len(findings))); e != nil {
		return nil, e
	}
	return obj{"version": req.Version, "findings": findings, "rows": len(table.Rows), "cached": table.Cached}, freshQuery(r.DB, actor, r.ID(), req.Version)
}
