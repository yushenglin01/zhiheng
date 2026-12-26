package agent

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"zhiheng/internal/core"
)

// Values sees only an already validated plan. The caller must look up
// dimension labels under the same user and pinned Rill release as the answer.
type Local struct {
	Values func(context.Context, core.Plan) ([]string, error)
}

func modelCatalog(s core.Spec) map[string]any {
	dims, metrics := []map[string]string{}, []map[string]string{}
	for _, d := range s.Dimensions {
		dims = append(dims, map[string]string{"key": d.Key, "name": d.Name, "aliases": d.Aliases})
	}
	for _, m := range s.Metrics {
		metrics = append(metrics, map[string]string{"key": m.Key, "name": m.Name, "unit": m.Unit, "note": m.Note, "aliases": m.Aliases, "aggregation": m.Agg})
	}
	result := map[string]any{"metrics": metrics, "dimensions": dims}
	if s.Business != nil {
		result["business"] = map[string]string{"topic": s.Business.Topic, "grain": s.Business.Grain, "calendar": s.Business.Calendar}
	}
	return result
}

var unsupported = regexp.MustCompile("为什么|归因|原因|预测|同比|环比|涨了|降了|高于|大于|小于|排名前|前[0-9]+|≥|≤|<|>|同比增长|增长率|平均每天|平均每人")
var connectors = regexp.MustCompile("帮我|请问|显示|统计|查看|看看|查询|展示|列出|比较|是多少|分别|合计|总计|总共|一共|多少|汇总|分组|各个|每个|按照|改成|换成|按日|趋势|走势|每天|每日|按天|逐日|只看|仅看|筛选|所有|全部|各自|总量|总和|情况|总额|一下|数据|结果|明细|[?？!！,，。；;、和与及的各按呢吧再是为到至有了在分请看总约]")
var intervals = regexp.MustCompile("上个月|上月|本月|这个月|上周|本周|这周|今日|今天|昨日|昨天|前天|最近一个月|近一个月")
var numerals = strings.NewReplacer("近一天", "近1天", "近三天", "近3天", "近七天", "近7天", "近两周", "近14天", "近一周", "近7天", "近十四天", "近14天", "近三十天", "近30天")
var whitespace = regexp.MustCompile(`\s+`)
var unknownText = core.Bad("有条件无法识别，未执行汇总。请使用完整指标名和一个分组维度。筛选可写作「维度=值 指标」")

func compact(s string) string { return strings.ToLower(whitespace.ReplaceAllString(s, "")) }

const filterLiteral = `\s*(?:=|＝|为|:|：)\s*(?:["“「]([^"”」]+)["”」]|([^\s,，。?？、]+))`

var valueAfterDimension = regexp.MustCompile("^" + filterLiteral)

func parseFilter(q string, s core.Spec) (string, string, string, error) {
	var key, value string
	for _, d := range s.Dimensions {
		// Quotes support embedded spaces. Blank values, more than one condition
		// and additional unexplained words will be rejected rather than dropped.
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(d.Name) + filterLiteral)
		m := re.FindAllStringSubmatch(q, -1)
		if len(m) == 0 {
			continue
		}
		if len(m) != 1 || key != "" {
			return "", "", "", core.Bad("一次仅支持一个精确筛选条件")
		}
		key, value = d.Key, strings.TrimSpace(m[0][1]+m[0][2])
		q = strings.Replace(q, m[0][0], " ", 1)
	}
	return q, key, value, nil
}

func stripDates(q string) string {
	// Remove date ranges without treating a date inside a metric as a condition.
	q = dates.ReplaceAllString(q, "")
	q = nDays.ReplaceAllString(q, "")
	q = intervals.ReplaceAllString(q, "")

	return q
}

type token struct{ word, key string }

func identify(q string, s core.Spec) (string, []string, string, error) {
	var tokens []token
	for _, m := range s.Metrics {
		tokens = append(tokens, token{compact(m.Name), m.Key}, token{m.Key, m.Key})
	}
	sort.SliceStable(tokens, func(i, j int) bool { return len(tokens[i].word) > len(tokens[j].word) })
	var metrics []string
	// Prefer the longest match so e.g. 付费人数 cannot be counted as 人数 too.
	for _, v := range tokens {
		if v.word != "" && strings.Contains(q, v.word) {
			if !slices.Contains(metrics, v.key) {
				metrics = append(metrics, v.key)
			}
			q = strings.ReplaceAll(q, v.word, " ")
		}
	}
	var group string
	dims := slices.Clone(s.Dimensions)
	sort.SliceStable(dims, func(i, j int) bool { return len(dims[i].Name) > len(dims[j].Name) })
	for _, d := range dims {
		if strings.Contains(q, compact(d.Name)) {
			if group != "" {
				return "", nil, "", core.Bad("一次仅支持一个分组维度，请选择其中一个")
			}
			group = d.Key
			q = strings.ReplaceAll(q, compact(d.Name), " ")
		}
	}
	if contains(q, "趋势", "每日", "按日", "每天", "走势", "按天", "逐日") {
		if group != "" {
			return "", nil, "", core.Bad("请在按日趋势和按维度分组中选择一种")
		}
		group = "day"
	}
	// Preserve the order of the semantic catalog for stable response tables.
	slices.SortStableFunc(metrics, func(a, b string) int {
		return slices.IndexFunc(s.Metrics, func(m core.Metric) bool { return m.Key == a }) - slices.IndexFunc(s.Metrics, func(m core.Metric) bool { return m.Key == b })
	})
	return q, metrics, group, nil
}

func remaining(q string) string { return compact(connectors.ReplaceAllString(q, "")) }
func (l Local) resolve(ctx context.Context, in Input, p *core.Plan, q string) error {
	if remaining(q) == "" {
		return nil
	}
	if p.FilterBy != "" || l.Values == nil || len(in.Spec.Dimensions) > 8 {
		return unknownText
	}
	found := false
	for _, d := range in.Spec.Dimensions {
		check := core.Plan{Source: p.Source, Metrics: p.Metrics[:1], From: p.From, To: p.To, Group: d.Key}
		if err := check.Check(in.Spec); err != nil {
			return err
		}
		labels, e := l.Values(ctx, check)
		if e != nil {
			return e
		}
		for _, label := range labels {
			text := compact(label)
			if utf8.RuneCountInString(text) < 2 || !strings.Contains(q, text) || remaining(strings.ReplaceAll(q, text, " ")) != "" {
				continue
			}
			if found && (p.FilterBy != d.Key || p.FilterValue != label) {
				return core.Bad("筛选值有歧义，请指定维度名和筛选值")
			}
			p.FilterBy, p.FilterValue = d.Key, label
			found = true
		}
	}
	if !found {
		return unknownText
	}
	return nil
}
func (l Local) Plan(ctx context.Context, in Input) (core.Plan, error) {
	q, key, val, e := parseFilter(numerals.Replace(in.Query), in.Spec)
	p := core.Plan{Source: in.Source, FilterBy: key, FilterValue: val}
	if e != nil {
		return p, e
	}
	q = strings.ReplaceAll(compact(q), "最近", "近")
	if unsupported.MatchString(q) || len(dates.FindAllString(q, -1)) > 2 || len(nDays.FindAllString(q, -1))+len(intervals.FindAllString(q, -1)) > 1 {
		return p, unknownText
	}
	if len(dates.FindAllString(q, -1)) > 0 && (intervals.MatchString(q) || nDays.MatchString(q)) {
		return p, unknownText
	}
	var explicit bool
	p.From, p.To, explicit = LocalWindow(q, in.Today)
	last := in.Prior
	if last != nil && (last.Source != p.Source || last.Check(in.Spec) != nil) {
		last = nil
	}
	if !explicit && last != nil {
		p.From, p.To = last.From, last.To
	}
	clear := contains(q, "取消筛选", "不筛选", "全部", "所有")
	q = strings.NewReplacer("取消筛选", "", "不筛选", "").Replace(q)
	rest, metrics, group, e := identify(stripDates(q), in.Spec)
	if e != nil {
		return p, e
	}
	p.Metrics, p.Group = metrics, group
	if len(metrics) == 0 && last != nil && (explicit || group != "" || key != "" || clear || contains(q, "只看", "仅看")) {
		p.Metrics = slices.Clone(last.Metrics)
	}
	if len(p.Metrics) == 0 {
		return p, core.Bad("没有识别到可用指标。请使用本数据源中的指标名称，或切换到知识检索")
	}
	if p.Group == "" && last != nil && (explicit || key != "" || clear) && !contains(q, "总计", "合计", "一共", "总共", "汇总") {
		p.Group = last.Group
	}
	if e = p.Check(in.Spec); e != nil {
		return p, e
	}
	if e = l.resolve(ctx, in, &p, rest); e != nil {
		return p, e
	}
	if last != nil && p.FilterBy == "" && !clear {
		p.FilterBy, p.FilterValue = last.FilterBy, last.FilterValue
	}
	if p.FilterBy == "" && contains(q, "只看", "仅看", "筛选") {
		return p, unknownText
	}
	if contains(q, "按日", "按天", "每天", "每日", "趋势", "走势") && p.Group != "day" {
		return p, unknownText
	}
	if len(dates.FindAllString(q, -1)) == 1 && contains(q, "至今", "到现在") {
		return p, unknownText
	}
	return p, p.Check(in.Spec)
}
