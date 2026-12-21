// Package rules handles non-executable event patterns. Event data can supply
// scalar text, never a service alias, employee ID, destination or SQL.
package rules

import (
	"fmt"
	"github.com/robfig/cron/v3"
	"regexp"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/core"
)

type Filter struct {
	Expression string `json:"expression,omitempty"`
	Zone       string `json:"zone,omitempty"`
	Channel    string `json:"channel,omitempty"`
	Sender     string `json:"sender,omitempty"`
	Contains   string `json:"contains,omitempty"`
	RefID      int64  `json:"refId,omitempty"`
	Phase      string `json:"phase,omitempty"`
	Rate       int    `json:"rate"`
	Cooldown   int    `json:"cooldown"`
}
type Message struct {
	EventID string `json:"eventId"`
	Topic   string `json:"topic"`
	Channel string `json:"channel,omitempty"`
	Sender  string `json:"sender,omitempty"`
	Content string `json:"content,omitempty"`
	Bot     bool   `json:"bot,omitempty"`
}
type Event struct {
	Message
	Phase string `json:"phase,omitempty"`
	RefID int64  `json:"refId,omitempty"`
}

var signalKey = regexp.MustCompile("^[a-zA-Z0-9_.:-]{1,96}$")
var zoneName = regexp.MustCompile("^[a-zA-Z0-9_/+-]{1,64}$")

func External(pattern string) bool {
	return slices.Contains([]string{"webhook", "channel_message", "content_match"}, pattern)
}
func (m Message) Validate() error {
	if !signalKey.MatchString(m.EventID) || !signalKey.MatchString(m.Topic) || m.Content != "" && !core.Text(m.Content, 500) || m.Sender != "" && !core.Text(m.Sender, 96) || m.Channel != "" && !signalKey.MatchString(m.Channel) {
		return core.Bad("请提供有效的业务事件编号、主题和 500 字以内的单行内容")
	}
	if m.Topic == "channel_message" && (m.Sender == "" || m.Channel == "") {
		return core.Bad("渠道消息需要渠道与发送者")
	}
	if slices.Contains([]string{"cron", "agent_lifecycle", "workflow_completion"}, m.Topic) {
		return core.Bad("不能从外部提交内部事件")
	}
	return nil
}
func (f Filter) Validate(pattern string) error {
	if f.Rate < 1 || f.Rate > 60 || f.Cooldown < 0 || f.Cooldown > 86400 || f.RefID < 0 {
		return core.Bad("每分钟限额为 1 至 60 次，冷却时间为 0 至 86400 秒")
	}
	if pattern != "cron" && (f.Zone != "" || f.Expression != "") || pattern != "channel_message" && (f.Channel != "" || f.Sender != "") || pattern != "content_match" && f.Contains != "" || !slices.Contains([]string{"agent_lifecycle", "workflow_completion"}, pattern) && (f.RefID != 0 || f.Phase != "") {
		return core.Bad("条件与事件类型不匹配")
	}
	switch pattern {
	case "cron":
		_, e := f.Next(time.Now())
		return e
	case "webhook":
	case "agent_lifecycle":
		if !slices.Contains([]string{"", "spawned", "disabled", "enabled", "terminated"}, f.Phase) {
			return core.Bad("员工事件类型无效")
		}
	case "workflow_completion":
		if !slices.Contains([]string{"", "succeeded", "failed"}, f.Phase) {
			return core.Bad("工作流结束状态无效")
		}
	case "content_match":
		if !core.Text(f.Contains, 120) {
			return core.Bad("请输入要匹配的内容")
		}
	case "channel_message":
		if f.Channel != "" && !signalKey.MatchString(f.Channel) || f.Sender != "" && !core.Text(f.Sender, 96) {
			return core.Bad("渠道或发送者无效")
		}
	default:
		return core.Bad("未知触发方式")
	}
	return nil
}
func (f Filter) Match(pattern string, e Event) bool {
	if e.Bot {
		return false
	}
	switch pattern {
	case "cron":
		return e.Topic == "cron"
	case "webhook":
		return !slices.Contains([]string{"channel_message", "agent_lifecycle", "workflow_completion", "cron"}, e.Topic)
	case "channel_message":
		return e.Topic == pattern && (f.Sender == "" || f.Sender == e.Sender) && (f.Channel == "" || f.Channel == e.Channel)
	case "content_match":
		return f.Contains != "" && strings.Contains(strings.ToLower(e.Content), strings.ToLower(f.Contains))
	case "agent_lifecycle", "workflow_completion":
		return e.Topic == pattern && (f.Phase == "" || f.Phase == e.Phase) && (f.RefID == 0 || f.RefID == e.RefID)
	}
	return false
}
func (f Filter) Next(after time.Time) (time.Time, error) {
	if !zoneName.MatchString(f.Zone) || f.Zone == "Local" || f.Zone[0] == '/' || !core.Text(f.Expression, 96) || strings.ContainsAny(f.Expression, "=@") || !slices.Contains([]int{5, 6}, len(strings.Fields(f.Expression))) {
		return time.Time{}, core.Bad("请输入五段或带秒的六段 Cron 和 IANA 时区")
	}
	loc, err := time.LoadLocation(f.Zone)
	if err != nil {
		return time.Time{}, core.Bad("时区无效")
	}
	parser := cron.NewParser(cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	sched, err := parser.Parse(f.Expression)
	if err != nil {
		return time.Time{}, core.Bad("无效的 Cron 表达式")
	}
	due := sched.Next(after.In(loc))
	if due.IsZero() {
		return time.Time{}, core.Bad("未来没有可执行的时间")
	}
	return due.UTC(), nil
}

var tokens = regexp.MustCompile(`\{\{[a-zA-Z]+\}\}`)

func (e Event) Expand(s string) (string, error) {
	fields := map[string]string{"{{content}}": e.Content, "{{topic}}": e.Topic, "{{sender}}": e.Sender, "{{channel}}": e.Channel, "{{phase}}": e.Phase, "{{refId}}": fmt.Sprint(e.RefID), "{{eventId}}": e.EventID}
	ok := true
	if rest := tokens.ReplaceAllString(s, ""); strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
		ok = false
	}
	out := tokens.ReplaceAllStringFunc(s, func(v string) string {
		f, exists := fields[v]
		if !exists {
			ok = false
		}
		return f
	})
	if !ok || !core.Text(strings.TrimSpace(out), 1000) {
		return "", core.Bad("事件模板字段无效、内容为空或长度超过限制")
	}
	return strings.TrimSpace(out), nil
}
