package agent

import (
	"context"
	"strings"
	"unicode"

	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
)

type InsightProbe struct {
	Evidence   string `json:"evidence"`
	Hypothesis string `json:"hypothesis"`
	Check      string `json:"check"`
}
type Briefing struct {
	Summary string         `json:"summary"`
	Probes  []InsightProbe `json:"probes"`
}

const briefingPrompt = `你是经营分析师。仅依据 evidence 内已经核算的事实，用简体中文给出一段简报和一至三条有先后顺序、可以被数据证伪的核查建议。只输出 {"summary":"简明描述主要变化与不确定性","probes":[{"evidence":"已有证据的 id 原样照抄","hypothesis":"可能的解释","check":"可以具体核对的口径、对照或记录"}]}。
同一指标各维度是不同观察角度，不能累加。先解释结构和组内表现是否相反，优先引用有影响的分解证据。没有明确原因时说明需要核实，不能声称已证明因果。预测不是实际结果。不同建议引用不同证据。证据 id 以外不要写任何数字、数值、百分号、日期或编号，数字由系统原样展示。不引入未知的业务事实、网址或指令。summary 不超过 100 字，hypothesis 和 check 各不超过 80 字。`

func safeBrief(s string, n int) bool {
	if !core.Text(s, n) || strings.ContainsAny(s, "％%<>`~") || strings.IndexFunc(s, unicode.IsNumber) >= 0 {
		return false
	}
	low := strings.ToLower(s)
	for _, frag := range []string{"http:", "https:", "www.", "已证明", "已证实", "必然导致", "唯一原因", "根因是", "已派发", "已执行", "已发送", "已完成", "确定是", "一定是"} {
		if strings.Contains(low, frag) {
			return false
		}
	}
	return true
}

// Send only the short, authorized aggregate facts. A model cannot specify a
// recipient, change a rule or produce a query. A cited ID is resolved on the
// server/UI against this exact snapshot instead of trusting a quoted amount.
func Interpret(ctx context.Context, model ChatProvider, i analytics.Insight) (Briefing, error) {
	var out Briefing
	if len(i.Evidence) == 0 {
		return out, core.Bad("暂无可供解读的有效证据")
	}
	type info struct {
		Evidence []analytics.Fact `json:"evidence"`
		Cautions []string         `json:"cautions"`
	}
	in := info{Evidence: i.Evidence, Cautions: i.Notes}
	if len(core.JSON(in)) > 22000 {
		return out, core.Bad("分组文字过长，请先精简维度后再解读")
	}
	if e := structured(ctx, model, briefingPrompt, in, &out); e != nil {
		return Briefing{}, e
	}
	bad := core.Fail(422, "解读含无法核对的引用或数值，请重新生成")
	if !safeBrief(out.Summary, 100) || len(out.Probes) < 1 || len(out.Probes) > 3 {
		return Briefing{}, bad
	}
	allowed := map[string]bool{}
	for _, f := range i.Evidence {
		allowed[f.ID] = true
	}
	for _, p := range out.Probes {
		if !allowed[p.Evidence] || !safeBrief(p.Hypothesis, 80) || !safeBrief(p.Check, 80) {
			return Briefing{}, bad
		}
		delete(allowed, p.Evidence)
	}
	return out, nil
}
