// Package workflow defines the constrained, declarative intranet workflow
// language. Node order is for presentation; dependencies determine execution.
package workflow

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type Spec struct {
	Inputs     []Parameter `json:"inputs,omitempty"`
	Name       string      `json:"name"`
	Note       string      `json:"note"`
	Nodes      []Node      `json:"nodes"`
	Recipients []int64     `json:"recipients"`
	Schedule   *Schedule   `json:"schedule,omitempty"`
}

type Node struct {
	Each       []string `json:"each,omitempty"`
	Serial     bool     `json:"serial,omitempty"`
	Template   string   `json:"template,omitempty"`
	JSON       bool     `json:"json,omitempty"`
	Expression string   `json:"expression,omitempty"`
	Strategy   string   `json:"strategy,omitempty"`
	Section    string   `json:"section,omitempty"`
	Delay      int      `json:"delay,omitempty"`
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Needs      []string `json:"needs"`
	AgentID    int64    `json:"agentId,omitempty"`
	SkillID    int64    `json:"skillId,omitempty"`
	SourceID   *int64   `json:"sourceId,omitempty"`
	Question   string   `json:"question,omitempty"`
	Follow     bool     `json:"follow,omitempty"`
	Metric     string   `json:"metric,omitempty"`
	Operator   string   `json:"operator,omitempty"`
	Value      *float64 `json:"value,omitempty"`
	Branch     string   `json:"branch,omitempty"`
}
type Schedule struct {
	Kind    string `json:"kind"`
	At      string `json:"at"`
	Weekday int    `json:"weekday,omitempty"`
}

var nodeKey = regexp.MustCompile("^[a-z][a-z0-9_]{0,31}$")
var clock = regexp.MustCompile("^([01][0-9]|2[0-3]):[0-5][0-9]$")

func (s *Schedule) Next(after time.Time) (*time.Time, error) {
	if s == nil {
		return nil, nil
	}
	if !clock.MatchString(s.At) || !(s.Kind == "daily" && s.Weekday == 0 || s.Kind == "weekly" && s.Weekday >= 1 && s.Weekday <= 7) {
		return nil, core.Bad("请按北京时间填写每日或每周的运行时间")
	}
	t, _ := time.Parse("15:04", s.At)
	y, m, d := after.In(config.Shanghai).Date()
	v := time.Date(y, m, d, t.Hour(), t.Minute(), 0, 0, config.Shanghai)
	if !v.After(after) {
		v = v.AddDate(0, 0, 1)
	}
	if s.Kind == "weekly" {
		v = v.AddDate(0, 0, (s.Weekday-int(v.Weekday())+7)%7)
	}
	return &v, nil
}

func (s Spec) validateGraph() error {
	if !core.Text(s.Name, 48) || s.Note != "" && !core.Text(s.Note, 240) {
		return core.Bad("请检查工作流名称和说明")
	}
	if len(s.Nodes) == 0 || len(s.Nodes) > 48 {
		return core.Bad("工作流需要 1 至 48 个节点")
	}
	if len(s.Recipients) > 12 {
		return core.Bad("单个工作流最多投递给 12 名收件人")
	}
	for i, v := range s.Recipients {
		if v <= 0 || slices.Contains(s.Recipients[:i], v) {
			return core.Bad("收件人编号无效或重复")
		}
	}
	if _, e := s.Schedule.Next(time.Now()); e != nil {
		return e
	}
	nodes := make(map[string]Node)
	children := make(map[string][]string)
	degree := make(map[string]int)
	var queue []string
	for _, n := range s.Nodes {
		if !nodeKey.MatchString(n.Key) || nodes[n.Key].Key != "" || !core.Text(n.Name, 40) {
			return core.Bad("请使用唯一的节点标识并填写节点名称")
		}
		nodes[n.Key] = n
		degree[n.Key] = len(n.Needs)
		if len(n.Needs) == 0 {
			queue = append(queue, n.Key)
		}
		for i, k := range n.Needs {
			if k == n.Key || slices.Contains(n.Needs[:i], k) {
				return core.Bad("不能依赖自身或重复连接同一节点")
			}
			children[k] = append(children[k], n.Key)
		}
	}
	var agents, leaves, reviews, delivery int
	for _, n := range s.Nodes {
		deps := len(n.Needs)
		var first Node
		for i, k := range n.Needs {
			parent, ok := nodes[k]
			if !ok {
				return core.Bad("节点引用了不存在的前置步骤")
			}
			if i == 0 {
				first = parent
			}
			if (parent.Kind == "gate" || parent.Kind == "condition") && (deps != 1 || n.Branch != "yes" && n.Branch != "no") {
				return core.Bad("条件分支须指定满足或不满足，且只能连接一个条件节点")
			}
		}
		if n.Branch != "" && first.Kind != "gate" && first.Kind != "condition" {
			return core.Bad("仅条件节点后可设置分支")
		}
		if n.Kind != "agent" && ((n.AgentID != 0 && n.Kind != "write_memory") || n.SkillID != 0 || n.SourceID != nil || n.Question != "" || n.Follow) {
			return core.Bad("请清除与节点类型不符的员工参数")
		}
		if n.Kind != "gate" && (n.Metric != "" || n.Operator != "" || n.Value != nil) {
			return core.Bad("请清除多余的条件参数")
		}
		if n.Kind != "condition" && n.Expression != "" || n.Kind != "compose" && (n.Template != "" || n.JSON) || n.Kind != "write_memory" && (n.Strategy != "" || n.Section != "") || n.Kind != "delay" && n.Delay != 0 {
			return core.Bad("存在与节点类型不相符的参数")
		}
		if len(children[n.Key]) == 0 {
			leaves++
		}
		switch n.Kind {
		case "agent":
			agents++
			if n.AgentID < 1 || n.SkillID < 1 || n.SourceID != nil && *n.SourceID <= 0 || !core.Text(n.Question, 500) {
				return core.Bad("请填写员工、技能和 500 字以内的任务")
			}
			if n.Follow && (deps != 1 || first.Kind != "agent" || first.AgentID != n.AgentID || first.SkillID != n.SkillID || (first.SourceID == nil) != (n.SourceID == nil) || first.SourceID != nil && *first.SourceID != *n.SourceID) {
				return core.Bad("连续追问需要同一员工、技能和数据源的单个上游节点")
			}
		case "compose":
			if deps < 1 || strings.TrimSpace(n.Template) == "" || len(n.Template) > 4096 || strings.ContainsRune(n.Template, 0) {
				return core.Bad("组合页面需要前置节点及 4 KiB 内的模板")
			}
		case "condition":
			if deps == 0 || len(children[n.Key]) == 0 || len(s.Recipients) > 0 {
				return core.Bad("表达式条件需要前置与后续分支，不允许跨用户投递")
			}
		case "write_memory":
			if deps != 1 || len(s.Recipients) > 0 || n.AgentID < 1 || !core.Text(n.Section, 48) || !slices.Contains([]string{"append", "replace_section", "upsert_kv", "overwrite"}, n.Strategy) {
				return core.Bad("请指定一个上游、个人员工工作记录分区及写入策略，不参与投递")
			}
		case "delay":
			if deps < 1 || n.Delay < 1 || n.Delay > 3600 {
				return core.Bad("等待节点至少需要一个前置步骤，且为 1 至 3600 秒")
			}
		case "merge":
			if deps < 2 {
				return core.Bad("汇总节点至少需要两个分支")
			}
		case "gate":
			if len(s.Recipients) > 0 {
				return core.Bad("对外投递的工作流不能用发起人的数值决定收件分支")
			}
			if deps != 1 || first.SourceID == nil || !core.Text(n.Metric, 64) || n.Value == nil || math.IsInf(*n.Value, 0) || math.IsNaN(*n.Value) || !slices.Contains([]string{"gt", "gte", "lt", "lte"}, n.Operator) {
				return core.Bad("条件须引用单个问数结果的指标和有效阈值")
			}
			if len(children[n.Key]) == 0 {
				return core.Bad("请为条件设置下一步")
			}
		case "approval":
			reviews++
			if deps != 1 || len(s.Recipients) > 0 && (len(children[n.Key]) != 1 || nodes[children[n.Key][0]].Kind != "delivery") {
				return core.Bad("审批需单个前置节点，投递流程的审批必须紧邻投递")
			}
		case "delivery":
			delivery++
			if deps != 1 || first.Kind != "approval" || len(children[n.Key]) != 0 {
				return core.Bad("投递前须由另一人审批，投递后不能再执行节点")
			}
		default:
			return core.Bad("未知节点类型")
		}
	}
	if agents == 0 || agents > 16 {
		return core.Bad("请选择 1 到 16 个员工执行步骤")
	}
	if leaves != 1 || reviews > 1 || delivery > 1 {
		return core.Bad("请将全部分支汇入同一个结束节点")
	}
	if (delivery == 1) != (len(s.Recipients) > 0) {
		return core.Bad("投递节点与收件人必须同时设置")
	}
	for i := 0; i < len(queue); i++ {
		for _, k := range children[queue[i]] {
			degree[k]--
			if degree[k] == 0 {
				queue = append(queue, k)
			}
		}
	}
	if len(queue) != len(s.Nodes) {
		return core.Bad("工作流存在循环依赖")
	}
	if reviews == 1 {
		return reviewBarrier(nodes, queue, children)
	}
	return nil
}

// A pending approval parks the entire run. A parallel sibling must never be
// in flight at that point. Both outcomes of upstream data decisions have to
// rejoin so the existence of a review request cannot signal a private value.
func reviewBarrier(nodes map[string]Node, order []string, children map[string][]string) error {
	related := map[string]bool{}
	var review string
	for key, n := range nodes {
		if n.Kind == "approval" {
			review = key
			related[key] = true
		}
	}
	for i := len(order) - 1; i >= 0; i-- {
		key := order[i]
		if related[key] {
			for _, dep := range nodes[key].Needs {
				related[dep] = true
			}
		}
	}
	after := map[string]bool{review: true}
	for _, key := range order {
		if after[key] {
			for _, k := range children[key] {
				after[k] = true
			}
			continue
		}
		if !related[key] {
			return core.Bad("审批等待期间不能并行执行其他分支，请先汇总全部任务")
		}
		if n := nodes[key]; n.Kind == "gate" || n.Kind == "condition" {
			var yes, no bool
			for _, k := range children[key] {
				if related[k] {
					yes = yes || nodes[k].Branch == "yes"
					no = no || nodes[k].Branch == "no"
				}
			}
			if !yes || !no {
				return core.Bad("审批前的条件需要同时设置满足和不满足分支，并在审批前汇合")
			}
		}
	}
	return nil
}

// Ready treats a join as complete once all upstream branches settled. A
// skipped branch carries no output. False conditions never fall through.
type Progress struct {
	State  string
	Branch string
}

func (n Node) Ready(steps map[string]Progress) (ready, skip bool) {
	matched := len(n.Needs) == 0
	for _, k := range n.Needs {
		v := steps[k]
		switch v.State {
		case "succeeded":
			if n.Branch == "" || v.Branch == n.Branch {
				matched = true
			}
		case "skipped":
		default:
			return false, false
		}
	}
	return true, !matched
}
func (n Node) Decide(total core.Row) (string, error) {
	value, ok := total[n.Metric].(float64)
	if !ok || n.Value == nil || math.IsInf(value, 0) || math.IsNaN(value) {
		return "", core.Bad("问数汇总中没有该数值指标，条件未执行")
	}
	if n.Operator == "gt" && value > *n.Value || n.Operator == "gte" && value >= *n.Value || n.Operator == "lt" && value < *n.Value || n.Operator == "lte" && value <= *n.Value {
		return "yes", nil
	}
	return "no", nil
}
