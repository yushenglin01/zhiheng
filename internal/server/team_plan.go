package server

import (
	"regexp"
	"slices"
	"strings"

	"zhiheng/internal/agent"
	"zhiheng/internal/core"
)

// Routing only suggests tasks. Both a manual plan and this plan undergo
// the same role, employee, service and source preflight before dispatch.
var clauses = regexp.MustCompile("[；;。]+|[，, ]*(?:然后|随后|接着|并且|同时|再请|再由)[，, ]*")

func staffRoute(t teamConfig, q string) (teamMember, string, error) {
	var winner teamMember
	best := -1
	for _, m := range t.Members {
		if strings.Contains(q, "@"+m.Name) && len(m.Name) > len(winner.Name) {
			winner = m
		}
	}
	if winner.AgentID != 0 {
		q = strings.TrimSpace(strings.TrimLeft(strings.ReplaceAll(q, "@"+winner.Name, ""), " ：:，,"))
		if q == "" || strings.Contains(q, "@") {
			return teamMember{}, "", core.Bad("每个子任务只能点名一位成员，请用分号分开")
		}
		return winner, q, nil
	}
	if strings.Contains(q, "@") {
		return teamMember{}, "", core.Bad("请点名本团队中存在的员工")
	}
	for _, m := range t.Members {
		if m.AgentID == t.LeadID && t.Coordinator && m.Kind != "chat" || m.Kind == "tool" {
			continue
		}
		score := 0
		if m.AgentID == t.LeadID {
			score++
		}
		if m.Kind == "chat" {
			score += 2
		}
		for _, word := range map[string][]string{"data": {"消耗", "收入", "销量", "数值", "趋势", "环比", "统计", "取数", "昨天", "近7天", "投放", "金额", "订单", "排名", "按渠道"}, "knowledge": {"文档", "知识", "规范", "制度", "流程", "查询口径", "口径", "如何", "定义", "是什么", "依据", "手册", "检索", "查找"}, "chat": {"草稿", "总结", "提炼", "复核", "汇总", "撰写", "建议", "写作", "分析"}}[m.Kind] {
			if strings.Contains(q, word) {
				score += 8
				if word == "口径" || word == "定义" {
					score += 14
				}
			}
		}
		for _, w := range strings.FieldsFunc(m.Duty, func(r rune) bool { return strings.ContainsRune(" ，、/；", r) }) {
			if len([]rune(w)) >= 2 && strings.Contains(q, w) {
				score += 6
			}
		}
		if score > best {
			winner = m
			best = score
		}
	}
	if best < 0 {
		return teamMember{}, "", core.Bad("请点名执行成员，工具技能必须手工指定")
	}
	return winner, q, nil
}
func decompose(t teamConfig, p teamRequest) ([]workOrder, error) {
	parts := clauses.Split(p.Goal, -1)
	var tasks []workOrder
	for _, q := range parts {
		q = strings.Trim(strings.TrimSpace(q), "，,")
		if q == "" {
			continue
		}
		m, text, e := staffRoute(t, q)
		if e != nil {
			return nil, e
		}
		v := workOrder{Title: agent.Clip(text, 38), AgentID: m.AgentID, SkillID: m.SkillID, Question: text, Needs: []int{}}
		if m.Kind == "data" {
			v.SourceID = p.SourceID
		}
		if m.Kind == "chat" && len(tasks) > 0 && p.Share {
			v.Consult = true
			for j := max(0, len(tasks)-8); j < len(tasks); j++ {
				v.Needs = append(v.Needs, j+1)
			}
		}
		tasks = append(tasks, v)
	}
	if len(tasks) == 0 {
		return nil, core.Bad("请填写可执行的团队目标")
	}
	if p.Rounds > 0 {
		var writers []teamMember
		for _, m := range t.Members {
			if m.Kind == "chat" && m.AgentID != t.LeadID {
				writers = append(writers, m)
			}
		}
		if m := t.member(t.LeadID); m.Kind == "chat" {
			writers = append(writers, m)
		}
		if len(writers) == 0 {
			return nil, core.Bad("自动讨论需要至少一名具备文本能力的成员")
		}
		if len(tasks) > 8 {
			return nil, core.Bad("自动讨论最多引用 8 项初始任务")
		}
		prev := []int{}
		for i := range tasks {
			prev = append(prev, i+1)
		}
		for round := 0; round < p.Rounds; round++ {
			last := round == p.Rounds-1
			for i, w := range writers {
				caption := "核对分歧并提出修订意见"
				if last && i == len(writers)-1 {
					caption = "汇总已核实的结论，列明依据、分歧与待确认事项"
				}
				tasks = append(tasks, workOrder{Title: caption, AgentID: w.AgentID, SkillID: w.SkillID, Question: caption + "。分工为" + w.Duty, Needs: slices.Clone(prev), Consult: true})
				prev = append(prev, len(tasks))
				if len(prev) > 8 {
					prev = prev[len(prev)-8:]
				}
			}
		}
	}
	return tasks, nil
}
