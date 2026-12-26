package agent

import (
	"context"
	"strings"
	"testing"
	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
)

func TestInterpretEvidenceOnly(t *testing.T) {
	i := analytics.Insight{Scope: "private-dept", Main: analytics.Movement{Current: 987654}, Evidence: []analytics.Fact{{ID: "k1-mix", Text: "结构变化影响 -35 个百分点"}}}
	good := Briefing{Summary: "结构变化抵消了组内改善", Probes: []InsightProbe{{Evidence: "k1-mix", Hypothesis: "投放可能向低回报渠道倾斜", Check: "按渠道核对预算变更与实际消耗"}}}
	f := &biChat{answer: core.JSON(good)}
	out, err := Interpret(context.Background(), f, i)
	if err != nil || out.Summary != good.Summary || !strings.Contains(f.input.Message, "-35") || strings.Contains(f.input.Message, "private") || strings.Contains(f.input.Message, "987654") {
		t.Fatal(err, f.input.Message)
	}
	for _, bad := range []string{strings.Replace(f.answer, "k1-mix", "absent", 1), strings.Replace(f.answer, "改善", "改善95%", 1), strings.Replace(f.answer, "可能", "一定是", 1), strings.Replace(f.answer, "可能", "已证实", 1), strings.Replace(f.answer, "{", `{"assignee":22,`, 1), core.JSON(Briefing{Summary: "变化", Probes: append(good.Probes, good.Probes...)})} {
		fake := &biChat{answer: bad}
		if _, err = Interpret(context.Background(), fake, i); err == nil {
			t.Error(bad)
		}
	}
	if _, err = Interpret(context.Background(), f, analytics.Insight{}); err == nil || f.calls != 1 {
		t.Fatal("sent empty evidence")
	}
}
