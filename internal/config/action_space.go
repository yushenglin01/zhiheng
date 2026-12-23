package config

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"zhiheng/internal/core"
)

// These additions are opt-in per service. Keep the original arguments and
// provider stamps unchanged for deployed read-only browsers and single jobs.
type ActionSpace struct {
	SessionHosts  []string          `json:"sessionHosts,omitempty"`
	UploadTargets []string          `json:"uploadTargets,omitempty"`
	Wheels        map[string]string `json:"wheels,omitempty"`
}

var (
	LabName    = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)
	projectKey = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}@[1-9][0-9]{0,15}$`)
	wheelName  = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,49}==[0-9][0-9a-z.]{0,29}$`)
	scriptKey  = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,47}@[1-9][0-9]{0,15}:scripts/[a-zA-Z0-9_][a-zA-Z0-9_./-]{0,130}\.(py|sh)$`)
	labPart    = regexp.MustCompile(`^[\p{Han}a-zA-Z0-9_][\p{Han}a-zA-Z0-9_. -]{0,79}$`)
)

func LabPath(name string) bool {
	if len(name) > 180 || strings.Contains(name, "..") || strings.Count(name, "/") > 5 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !labPart.MatchString(part) || strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") || slices.Contains([]string{"__proto__", "prototype", "constructor"}, part) {
			return false
		}
	}
	return true
}

func (c Extension) actionURL(raw string) *url.URL {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() || !slices.Contains(c.Hosts, strings.ToLower(u.Hostname())) || strings.Contains(raw, "\\") {
		return nil
	}
	return u
}
func (c Extension) validSpace() bool {
	w := c.Workspace
	if w == nil {
		return true
	}
	if c.Protocol == "sandbox" {
		if len(w.SessionHosts)+len(w.UploadTargets) > 0 || len(w.Wheels) > 40 {
			return false
		}
		for k, v := range w.Wheels {
			if !wheelName.MatchString(k) || !moduleDigest.MatchString(v) {
				return false
			}
		}
		return true
	}
	if c.Protocol != "browser" || len(w.Wheels) > 0 || len(w.SessionHosts) > 100 || len(w.UploadTargets) > 40 {
		return false
	}
	for _, h := range w.SessionHosts {
		if !slices.Contains(c.Hosts, h) {
			return false
		}
	}
	for _, s := range w.UploadTargets {
		u := c.actionURL(s)
		if u == nil || !core.Text(s, 300) || u.Path == "" || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || strings.Contains(s, "..") {
			return false
		}
	}
	return true
}
func (c Extension) actionParams() map[string]ToolParam {
	params := c.basicActionParams()
	if c.Workspace == nil {
		return params
	}
	field := func(label string) ToolParam { return ToolParam{Type: "string", Label: label} }
	params["project"] = field("本人项目与版本")
	switch c.Protocol {
	case "sandbox":
		for _, key := range []string{"language", "code"} {
			p := params[key]
			p.Required = false
			params[key] = p
		}
		params["packages"] = field("安装固定版本的依赖")
		params["script"] = field("已启用技能的脚本")
		params["argv"] = ToolParam{Type: "array", Label: "脚本参数", Items: &ToolParam{Type: "string"}}
	case "browser":
		params["profile"] = field("独立登录会话")
		fields := params["steps"].Items.Properties
		op := fields["action"]
		op.Enum = append(op.Enum, "open", "upload")
		fields["action"] = op
		fields["selector"] = field("CSS 选择器")
		fields["destination"] = field("获准上传地址")
	}
	return params
}

func (c Extension) validateSandbox(args map[string]any) error {
	ref, p := args["project"].(string)
	if p && !projectKey.MatchString(ref) {
		return core.Bad("请选择有效的项目版本")
	}
	key, k := args["script"].(string)
	_, l := args["language"]
	code, b := args["code"].(string)
	if k {
		if l || b || !scriptKey.MatchString(key) || !LabPath(strings.Split(key, ":")[1]) {
			return core.Bad("技能脚本与临时代码只能选择一项")
		}
	} else if !l || !b || strings.TrimSpace(code) == "" {
		return core.Bad("请填写运行环境和代码，或选择已启用的技能脚本")
	}
	if list, ok := args["argv"].([]any); ok {
		if len(list) > 12 {
			return core.Bad("脚本最多接受 12 项参数")
		}
		for _, v := range list {
			if !core.Text(v.(string), 240) {
				return core.Bad("每个脚本参数限单行 240 字")
			}
		}
	}
	if list, ok := args["packages"].(string); ok {
		seen := map[string]bool{}
		for _, spec := range strings.Split(list, ",") {
			name, _, _ := strings.Cut(spec, "==")
			if seen[name] || len(seen) >= 6 || c.Workspace.Wheels[spec] == "" {
				return core.Bad("请从批准的依赖中选择至多 6 个固定版本")
			}
			seen[name] = true
		}
	}
	return nil
}

func (c Extension) validateBrowser(args map[string]any) error {
	u := c.actionURL(args["url"].(string))
	if u == nil {
		return core.Bad("请使用已开放站点的 HTTPS 地址，不可携带账号或端口")
	}
	if profile, ok := args["profile"].(string); ok && (!LabName.MatchString(profile) || !slices.Contains(c.Workspace.SessionHosts, u.Hostname())) {
		return core.Bad("起始站点未启用登录会话或名称无效")
	}
	steps, _ := args["steps"].([]any)
	if len(steps) > 8 {
		return core.Bad("网页操作最多 8 步")
	}
	uploads := 0
	for _, item := range steps {
		step := item.(map[string]any)
		action := step["action"].(string)
		sel, s := step["selector"].(string)
		val, v := step["value"].(string)
		dest, d := step["destination"].(string)
		if action == "open" {
			u = c.actionURL(val)
			if s || d || u == nil {
				return core.Bad("跨站打开仅接受获准的 HTTPS 地址")
			}
			continue
		}
		if !s || !core.Text(sel, 240) || strings.Contains(sel, ">>") || d != (action == "upload") {
			return core.Bad("请检查网页操作的选择器和目标地址")
		}
		switch action {
		case "upload":
			target := c.actionURL(dest)
			if uploads != 0 || target == nil || target.Host != u.Host || !slices.Contains(c.Workspace.UploadTargets, dest) || !LabPath(val) {
				return core.Bad("仅允许向当前站点的已批准地址提交一份项目文件")
			}
			uploads++
		case "press":
			if !slices.Contains([]string{"Enter", "Escape", "Tab", "ArrowDown", "ArrowUp"}, val) {
				return core.Bad("请检查按键")
			}
		case "fill":
			if !v || utf8.RuneCountInString(val) > 500 {
				return core.Bad("请填写 500 字内的输入内容")
			}
		default:
			if v {
				return core.Bad("该操作无需输入内容")
			}
		}
	}
	ref, p := args["project"].(string)
	if p != (uploads == 1) || p && !projectKey.MatchString(ref) {
		return core.Bad("上传需要指定本人项目和版本")
	}
	return nil
}
