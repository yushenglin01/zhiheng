package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
)

const dashboardPrompt = `根据授权口径设计一份完整的交互看板。只返回 JSON，示意结构
{"title":"经营看板","from":"YYYY-MM-DD","to":"YYYY-MM-DD","compare":true,"metrics":["s1_cost","s2_paid"],"links":[{"name":"渠道","fields":["c2","c4"]}],"formulas":[{"name":"投放回报率","op":"percent","left":"s2_paid","right":"s1_cost"}],"charts":[{"group":"day","metric":"s1_cost","kind":"line"},{"group":"k1","metric":"calc1","kind":"bar"}],"filterBy":"","filterValue":""}
只能选各来源真实指标 key，每张业务表至少选一个指标。覆盖 required 和明确需求。相同含义的表不可重复相加。不得发明、写 SQL、设权限或填入任何统计数。日期须严格使用 requestedFrom 和 requestedTo（提供时），环比仅指前一等长区间。用户未指定期间优先最近七个有数据的自然日。
当某来源 lookup=true 时，它是用户指定的快照维表，绝不能选择其中的指标。每张维表至少提供一个与所有业务表相同的键和一个只存在于维表的展示属性。仅匹配用途的业务键可隐藏，其他业务维度在维表位置留空。举例，前两张按渠道和游戏对比，第三张为游戏分组维表，links 可写 [{"name":"渠道","fields":["c2","c3",""]},{"name":"游戏","fields":["c3","c2","c4"]},{"name":"游戏分组","fields":["","","c5"]}]。仅使用实际存在的字段。
除自动提供的按日趋势 day、指标合计和部门权限外，推荐对齐业务含义相同的关键维度。links 按次序自动编号 k1,k2,k3 等，每项 fields 按 sources 顺序列出每个表对应的维度 key。单来源也填长度为 1 的数组。不要从字段位置推测。多表优先用共同粒度，如同时有渠道和游戏则均应关联。最多展示三个维度。仅用于匹配的 ID 可写 hidden:true。只有根据共同键能唯一确定的单表属性才可只填一项，其余位置用空字符串。维度不可重复。仅当存在明确条件时 filterBy 用公共列编号 k1 等，filterValue 原样摘自需求。无条件则二者为空。不要生成编码翻译。
formulas 仅在需求中有跨列计算且授权目录未提供该指标时使用。op 可用 difference 同单位差额、percent 同单位百分比（左÷右×100）、quotient 左÷右。操作数必须均为 metrics 中的已发布 key。每项自动编号 calc1,calc2 等。基础指标与计算量合计最多 8 个。金额按已发布单位，不手动换算。缺少定义时切勿猜测。
charts 选择 1 到 6 张最能说明问题的图，day 和每个未隐藏的分组各 1 至 2 张，分组和指标的组合不能重复。metric 使用 metrics 的 key 或 calc1 等编号。metrics 数组只列基础指标，不含 calc。每日趋势用 line，分类比较用 bar，占比用 donut，仅明细用 table，不确定用 auto。若无法完成只返回 {"clarify":"metric"}，原因可为 metric、group、filter、date、unsupported。`

// Different sources can use the same dimension word. It denotes a proposed
// correspondence, not a choice between the sources. Metric ambiguity is
// resolved independently before a model sees the request.
func DashboardTerms(question string, src []analytics.Source, answers map[string]string) (Terms, error) {
	spec := analytics.Catalog(src)
	seen := map[string]bool{}
	for _, s := range src {
		for _, d := range s.Spec.Dimensions {
			for _, label := range append([]string{d.Name}, core.Aliases(d.Aliases)...) {
				k := compact(label)
				if seen[k] {
					continue
				}
				seen[k] = true
				spec.Dimensions = append(spec.Dimensions, core.Dimension{Key: fmt.Sprintf("dimension%d", len(spec.Dimensions)+1), Name: label})
			}
		}
	}
	terms, e := ResolveTerms(question, spec, answers)
	if e == nil {
		for i, k := range terms.Dimensions {
			d, _ := spec.Dimension(k)
			terms.Dimensions[i] = d.Name
		}
	}
	return terms, e
}
func linkNamed(src []analytics.Source, l analytics.Link, word string) bool {
	if compact(l.Name) == compact(word) {
		return true
	}
	for i, k := range l.Fields {
		if i >= len(src) {
			break
		}
		d, ok := src[i].Spec.Dimension(k)
		if ok && (compact(d.Name) == compact(word) || slices.ContainsFunc(core.Aliases(d.Aliases), func(a string) bool { return compact(a) == compact(word) })) {
			return true
		}
	}
	return false
}
func DesignDashboard(ctx context.Context, model ChatProvider, src []analytics.Source, terms Terms, today time.Time) (analytics.Plan, error) {
	var p analytics.Plan
	if terms.Clarify != nil {
		return p, terms.Clarify.Error()
	}
	if len(src) < 1 || len(src) > 4 {
		return p, core.Bad("请选择 1 到 4 个已发布的数据源")
	}
	var sources []fields
	var dims core.Spec
	for _, word := range terms.Dimensions {
		dims.Dimensions = append(dims.Dimensions, core.Dimension{Key: word, Name: word})
	}
	raw, filterBy, filterValue, err := parseFilter(terms.Question, dims)
	if err != nil {
		return p, err
	}
	q := numerals.Replace(raw)
	if contains(strings.ToLower(q), "同比", "去年同期", "预测", "执行sql", "执行 sql", "全表明细", "连接密码", "排除") {
		return p, clarificationReason("unsupported")
	}
	start, end := analytics.CommonRange(src)
	lookups := 0
	for _, s := range src {
		if s.Lookup {
			lookups++
		}
	}
	if lookups == len(src) || lookups > 2 {
		return p, core.Bad("至少一张业务表，快照维表最多两张")
	}
	if start > end {
		return p, core.Bad("各来源没有共同的日期范围，请先刷新或调整来源")
	}
	for i, s := range src {
		p.Sources = append(p.Sources, s.Ref)
		spec := s.Spec
		if s.Lookup {
			spec.Metrics = nil
		}
		spec.Metrics = slices.Clone(spec.Metrics)
		for j, m := range spec.Metrics {
			spec.Metrics[j].Key = analytics.Measure(i, m.Key)
		}
		sources = append(sources, fields{"source": i + 1, "name": s.Name, "lookup": s.Lookup, "catalog": modelCatalog(spec)})
	}
	request := fields{"question": terms.Question, "required": terms.Metrics, "sources": sources, "availableFrom": start, "availableTo": end, "today": today.Format(time.DateOnly)}
	if len(dates.FindAllString(q, 3)) > 2 {
		return p, clarificationReason("date")
	}
	from, to, explicit := LocalWindow(q, today)
	if !explicit && !contains(q, "月", "季度", "年", "星期", "截至", "截止", "至今", "周一", "周日", "上期", "本期") && (strings.Contains(q, "周报") || strings.Contains(q, "日报")) {
		last, _ := time.Parse(time.DateOnly, end)
		from, to, explicit = end, end, true
		if strings.Contains(q, "周报") {
			from = last.AddDate(0, 0, -6).Format(time.DateOnly)
		}
	}
	if explicit {
		request["requestedFrom"] = from
		request["requestedTo"] = to
	}
	var res struct {
		analytics.Design
		Clarify string `json:"clarify"`
	}
	if e := structured(ctx, model, dashboardPrompt, request, &res); e != nil {
		return p, e
	}
	if res.Clarify != "" {
		return p, clarificationReason(res.Clarify)
	}
	if explicit && (res.From != from || res.To != to) || contains(q, "环比", "前一期", "前一周", "对比前", "比较前") && !res.Compare {
		return p, clarificationReason("date")
	}
	if err := terms.Check(res.Metrics); err != nil {
		return p, err
	}
	if filterBy != "" {
		valid := false
		for i, l := range res.Links {
			if analytics.Key(i) == res.FilterBy && linkNamed(src, l, filterBy) {
				valid = true
			}
		}
		if !valid || res.FilterValue != filterValue {
			return p, clarificationReason("filter")
		}
	}
	hasFilter := contains(q, "只看", "仅看", "筛选", "限定")
	if res.FilterBy == "" && (hasFilter || contains(q, "=", "＝")) ||
		res.FilterBy != "" && filterBy == "" && !hasFilter ||
		res.FilterValue != "" && !strings.Contains(terms.Question, res.FilterValue) {
		return p, clarificationReason("filter")
	}
	for _, word := range terms.Dimensions {
		if !slices.ContainsFunc(res.Links, func(l analytics.Link) bool { return linkNamed(src, l, word) && (!l.Hidden || word == filterBy) }) {
			return p, clarificationReason("group")
		}
	}
	for _, l := range res.Links {
		if len(l.Labels) > 0 {
			return p, core.Bad("编码翻译需手动确认，请复核关联字段")
		}
	}
	p.Design, p.Match = res.Design, "strict"
	// Do not treat coincident dates as an implicit business key. The caller
	// may ask for confirmation of a date-only association before execution.
	check := p
	if len(src) > 1 && lookups == 0 && !slices.ContainsFunc(p.Links, func(l analytics.Link) bool { return !slices.Contains(l.Fields, "") }) {
		check.DayOnly = true
	}
	if _, e := analytics.Bind(check, src); e != nil {
		return p, e
	}
	return p, nil
}
