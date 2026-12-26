package agent

import (
	"context"
	"slices"
	"strings"
	"time"

	"zhiheng/internal/core"
)

// The first group is kept in the ordinary query. Existing saved reports have
// no layout and continue to run as a single query.
type ReportLayout struct {
	More    []string `json:"more"`
	Compare bool     `json:"compare"`
}
type ReportDesign struct {
	Title  string       `json:"title"`
	Plan   core.Plan    `json:"plan"`
	Layout ReportLayout `json:"layout"`
}

func (l *ReportLayout) Groups(plan core.Plan) ([]string, error) {
	out := []string{plan.Group}
	if l == nil {
		return out, nil
	}
	if len(l.More) > 3 {
		return nil, core.Bad("每份报表最多支持 4 个分组视图")
	}
	for _, k := range l.More {
		if k == "" || slices.Contains(out, k) {
			return nil, core.Bad("报表分组不可为空或重复")
		}
		out = append(out, k)
	}
	return out, nil
}

type proposedReport struct {
	Title       string   `json:"title"`
	Metrics     []string `json:"metrics"`
	Groups      []string `json:"groups"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	FilterBy    string   `json:"filterBy"`
	FilterValue string   `json:"filterValue"`
	Compare     bool     `json:"compare"`
	Clarify     string   `json:"clarify"`
}

const designPrompt = `根据已授权词典和问题生成一份统计报表。禁止自行计算，禁止猜测缺失的指标和维度。
返回 {"title":"简短中文标题","metrics":["指标key"],"groups":["维度key","day"],"from":"YYYY-MM-DD","to":"YYYY-MM-DD","filterBy":"","filterValue":"","compare":false}。
metrics 必须是词典里的 1 到 8 个 key，覆盖所有 required 及明确需求。groups 为零至四个不同的分组视图，每个只能是维度 key 或 day。按渠道和游戏要分别列出两个维度，趋势用 day，只问合计可为空数组。每张表自动显示汇总。只允许一个明确的等值筛选，filterBy 用维度 key，filterValue 必须摘录自问题。compare 表示对比前一个等长区间，环比或比较前期设 true。固定日期含首尾。有明确起止日期时严格遵循 requestedFrom 和 requestedTo。无日期的日报用快照最后一天，无日期的周报用快照最后七天。禁止擅自选择收件人、身份或数据源。缺少可用口径、时间有歧义、筛选超能力、要求同比或因果推断时仅返回 {"clarify":"metric"}，原因码可用 metric、date、filter、group、unsupported。`

func clarificationReason(reason string) error {
	switch strings.TrimSpace(reason) {
	case "date":
		return core.Bad("请指定一个明确的统计区间，例如 2026-12-19 至 2026-12-25")
	case "group":
		return core.Bad("请确认分组维度，当前数据源可能缺少所需分类")
	case "filter":
		return core.Bad("请指定一个精确筛选条件，例如「渠道=搜索广告」")
	case "unsupported":
		return core.Bad("当前支持授权指标汇总、趋势和前一等长区间对比，请调整问题")
	case "metric":
		return core.Bad("当前业务词典里找不到明确的指标，请指定可用指标或补充业务口径")
	default:
		return core.Bad("请明确指标、日期和一个可用的分组维度")
	}
}

func DesignReport(ctx context.Context, model ChatProvider, in Input, terms Terms, start, end string) (ReportDesign, error) {
	var out ReportDesign
	if terms.Clarify != nil {
		return out, terms.Clarify.Error()
	}
	raw, key, value, err := parseFilter(terms.Question, in.Spec)
	if err != nil {
		return out, err
	}
	q := numerals.Replace(raw)
	if contains(q, "同比", "去年同期", "跨数据源", "预测", "执行SQL", "执行 SQL") {
		return out, clarificationReason("unsupported")
	}
	if len(dates.FindAllString(q, 3)) > 2 {
		return out, clarificationReason("date")
	}
	from, to, explicit := LocalWindow(q, in.Today)
	request := fields{"question": terms.Question, "catalog": modelCatalog(in.Spec), "required": terms.Metrics,
		"today": in.Today.Format(time.DateOnly), "availableFrom": start, "availableTo": end}
	if explicit {
		request["requestedFrom"] = from
		request["requestedTo"] = to
	}
	var p proposedReport
	if e := structured(ctx, model, designPrompt, request, &p); e != nil {
		return out, e
	}
	if p.Clarify != "" {
		return out, clarificationReason(p.Clarify)
	}
	if !core.Text(p.Title, 60) {
		return out, core.Bad("请简化报表标题或重新生成")
	}
	if explicit && (p.From != from || p.To != to) {
		return out, clarificationReason("date")
	}
	if e := terms.Check(p.Metrics); e != nil {
		return out, e
	}
	if key != "" && (p.FilterBy != key || p.FilterValue != value) {
		return out, clarificationReason("filter")
	}
	if p.FilterValue != "" && !strings.Contains(terms.Question, p.FilterValue) {
		return out, clarificationReason("filter")
	}
	if p.FilterBy == "" && contains(q, "=", "＝", "只看", "仅看", "筛选", "限定", "排除") {
		return out, clarificationReason("filter")
	}
	if contains(q, "趋势", "按日", "逐日", "每日走势") && !slices.Contains(p.Groups, "day") {
		return out, clarificationReason("group")
	}
	for _, k := range terms.Dimensions {
		if p.FilterBy != k && !slices.Contains(p.Groups, k) {
			return out, clarificationReason("group")
		}
	}
	if contains(q, "环比", "前一期", "前一周", "对比前", "比较前") && !p.Compare {
		return out, clarificationReason("date")
	}
	out.Title = p.Title
	out.Plan = core.Plan{Source: in.Source, From: p.From, To: p.To, Metrics: p.Metrics, FilterBy: p.FilterBy, FilterValue: p.FilterValue}
	if len(p.Groups) > 0 {
		if p.Groups[0] == "" {
			return out, clarificationReason("group")
		}
		out.Plan.Group = p.Groups[0]
		out.Layout.More = p.Groups[1:]
	}
	out.Layout.Compare = p.Compare
	groups, e := out.Layout.Groups(out.Plan)
	if e != nil {
		return out, e
	}
	for _, group := range groups {
		check := out.Plan
		check.Group = group
		if e := check.Check(in.Spec); e != nil {
			return out, e
		}
	}
	return out, nil
}
