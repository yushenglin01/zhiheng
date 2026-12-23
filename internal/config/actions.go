package config

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"zhiheng/internal/core"
)

// ToolWorker is only available in the control space. Its key authenticates
// a local pull worker. It is never part of the client-visible tool catalog.
type ToolWorker struct {
	Key    string `json:"key"`
	Market bool   `json:"market,omitempty"`
}

func (c *Extension) IsAction() bool {
	return c != nil && (c.Protocol == "web_search" || c.Protocol == "browser" || c.Protocol == "sandbox")
}

func (c *Extension) Permission() string {
	if c.Protocol == "sandbox" {
		return "ai:tool:sandbox"
	}
	return "ai:tool:web"
}

var publicHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (c Extension) validHosts() bool {
	if c.Protocol != "browser" {
		return len(c.Hosts) == 0
	}
	if len(c.Hosts) == 0 || len(c.Hosts) > 100 {
		return false
	}
	for _, h := range c.Hosts {
		if len(h) > 253 || !publicHost.MatchString(h) || slices.Contains([]string{"localhost", "internal", "local", "lan", "home", "arpa", "test", "invalid", "onion"}, h[strings.LastIndexByte(h, '.')+1:]) {
			return false
		}
	}
	return true
}

func (c Extension) basicActionParams() map[string]ToolParam {
	switch c.Protocol {
	case "web_search":
		lo, hi := 1.0, 6.0
		return map[string]ToolParam{
			"query": {Type: "string", Label: "公开搜索词", Required: true},
			"limit": {Type: "integer", Label: "结果条数", Minimum: &lo, Maximum: &hi},
		}
	case "browser":
		return map[string]ToolParam{
			"url": {Type: "string", Label: "网页地址", Required: true},
			"steps": {Type: "array", Label: "操作步骤", Items: &ToolParam{Type: "object", Properties: map[string]ToolParam{
				"action":   {Type: "string", Label: "操作", Enum: []string{"read", "click", "fill", "press", "wait"}, Required: true},
				"selector": {Type: "string", Label: "CSS 选择器", Required: true},
				"value":    {Type: "string", Label: "输入内容或按键"},
			}}},
		}
	case "sandbox":
		return map[string]ToolParam{
			"language": {Type: "string", Label: "运行环境", Required: true, Enum: []string{"sh", "python"}},
			"code":     {Type: "string", Label: "命令或脚本", Required: true},
			"stdin":    {Type: "string", Label: "标准输入"},
		}
	}
	return nil
}

// ValidateAction is also called immediately before dispatch. In particular,
// do not send the employee's conversation, goal or identity as a search term.
func (c Extension) ValidateAction(args map[string]any) error {
	if !c.IsAction() || (MCPDefinition{Input: "input", Login: "actor", Department: "department", Params: c.actionParams()}).ValidateArguments(args) != nil {
		return core.Bad("请完整填写工具参数，每个文本字段最多 2000 字")
	}
	switch c.Protocol {
	case "sandbox":
		if c.Workspace != nil {
			return c.validateSandbox(args)
		}
	case "web_search":
		if !core.Text(args["query"].(string), 300) {
			return core.Bad("请输入 300 字内的单行公开搜索词")
		}
	case "browser":
		if c.Workspace != nil {
			return c.validateBrowser(args)
		}
		raw := args["url"].(string)
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() || !slices.Contains(c.Hosts, strings.ToLower(u.Hostname())) || strings.Contains(raw, "\\") {
			return core.Bad("请使用已开放站点的 HTTPS 地址，不可携带账号或端口")
		}
		steps, _ := args["steps"].([]any)
		if len(steps) > 8 {
			return core.Bad("网页操作最多 8 步")
		}
		for _, v := range steps {
			step := v.(map[string]any)
			action := step["action"].(string)
			selector := step["selector"].(string)
			value, set := step["value"].(string)
			if !core.Text(selector, 240) || strings.Contains(selector, ">>") ||
				(action == "press" && !slices.Contains([]string{"Enter", "Escape", "Tab", "ArrowDown", "ArrowUp"}, value)) ||
				(action == "fill" && (!set || utf8.RuneCountInString(value) > 500)) ||
				(set && action != "fill" && action != "press") {
				return core.Bad("请检查网页操作的选择器、输入内容和按键")
			}
		}
	}
	return nil
}
