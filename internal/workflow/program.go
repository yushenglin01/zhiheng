package workflow

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type Parameter struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Default string   `json:"default"`
	Choices []string `json:"choices,omitempty"`
}

func allowed(v string) bool {
	return !strings.Contains(v, "{{") && !strings.Contains(v, "}}") && core.Text(v, 100)
}
func (p Parameter) check(s string) error {
	if !allowed(s) {
		return core.Bad("请填写 100 字内的单行输入，不能含模板符号")
	}
	if p.Type != "choice" && len(p.Choices) > 0 {
		return core.Bad("仅枚举可以设置候选值")
	}
	switch p.Type {
	case "text":
	case "number":
		v, e := strconv.ParseFloat(s, 64)
		if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e12 {
			return core.Bad("输入数字不合法")
		}
	case "date":
		if _, e := time.Parse(time.DateOnly, s); e != nil {
			return core.Bad("日期格式应为 YYYY-MM-DD")
		}
	case "bool":
		if s != "true" && s != "false" {
			return core.Bad("请输入布尔值")
		}
	case "choice":
		if len(p.Choices) < 2 || len(p.Choices) > 30 || !slices.Contains(p.Choices, s) {
			return core.Bad("选项需要 2 到 30 个值，默认值需在其中")
		}
		for i, v := range p.Choices {
			if !allowed(v) || slices.Contains(p.Choices[:i], v) {
				return core.Bad("选项为空、超长或重复")
			}
		}
	default:
		return core.Bad("未知的输入参数类型")
	}
	return nil
}
func (s Spec) Bind(values map[string]string) (map[string]string, error) {
	if len(s.Inputs) > 12 || len(values) > len(s.Inputs) {
		return nil, core.Bad("工作流至多声明 12 个输入，不可传入额外参数")
	}
	out := map[string]string{}
	for _, p := range s.Inputs {
		if !nodeKey.MatchString(p.Key) || p.Key == "constructor" || p.Key == "prototype" || out[p.Key] != "" || !core.Text(p.Name, 32) {
			return nil, core.Bad("输入名称或标识无效、重复")
		}
		if e := p.check(p.Default); e != nil {
			return nil, e
		}
		value, ok := values[p.Key]
		if !ok {
			value = p.Default
		}
		if e := p.check(value); e != nil {
			return nil, e
		}
		out[p.Key] = value
	}
	for k := range values {
		if _, ok := out[k]; !ok {
			return nil, core.Bad("输入参数未声明")
		}
	}
	return out, nil
}
func (s Spec) Validate() error { _, e := s.Compile(); return e }

// Compile turns each finite loop into individually auditable tasks and a
// join. No jump, recursion, hidden calls or unbounded dynamic task expansion.
func (s Spec) Compile() (Spec, error) {
	values, e := s.Bind(nil)
	if e != nil {
		return Spec{}, e
	}
	if len(s.Nodes) > 48 {
		return Spec{}, core.Bad("节点上限为 48")
	}
	out := s
	out.Nodes = nil
	for _, n := range s.Nodes {
		if len(n.Each) == 0 {
			if n.Serial {
				return Spec{}, core.Bad("只能为批量步骤指定串行")
			}
			out.Nodes = append(out.Nodes, n)
			continue
		}
		if n.Kind != "agent" || len(n.Each) < 2 || len(n.Each) > 12 || n.Follow || !strings.Contains(n.Question, "{{item}}") || len(n.Key) > 27 || utf8.RuneCountInString(n.Name) > 36 {
			return Spec{}, core.Bad("批量员工步骤须使用 {{item}} 并设置 2 到 12 项")
		}
		join := Node{Key: n.Key, Name: n.Name, Kind: "merge"}
		for i, item := range n.Each {
			if !allowed(item) || slices.Contains(n.Each[:i], item) {
				return Spec{}, core.Bad("批量输入无效或重复")
			}
			child := n
			child.Serial = false
			child.Each = nil
			child.Key = fmt.Sprintf("%s__%d", n.Key, i+1)
			child.Name = fmt.Sprintf("%s %d", n.Name, i+1)
			child.Question = strings.ReplaceAll(n.Question, "{{item}}", item)
			if i > 0 && n.Serial {
				child.Needs = []string{join.Needs[i-1]}
				child.Branch = ""
			}
			join.Needs = append(join.Needs, child.Key)
			out.Nodes = append(out.Nodes, child)
		}
		out.Nodes = append(out.Nodes, join)
	}
	if e := out.validateGraph(); e != nil {
		return Spec{}, e
	}
	for _, n := range out.Nodes {
		if n.Kind == "agent" {
			if _, e := n.Task(values); e != nil {
				return Spec{}, e
			}
		}
		if n.Kind == "compose" || n.Kind == "condition" {
			env := Context{Values: values, Spec: out, Outputs: map[string]Value{}, FlowID: 1, At: time.Now(), Check: true}
			for _, k := range n.Needs {
				env.Outputs[k] = Value{Text: "example"}
			}
			if n.Kind == "compose" {
				if _, e := env.Compose(n); e != nil {
					return Spec{}, e
				}
			} else if _, e := env.Condition(n); e != nil {
				return Spec{}, e
			}
		}
	}
	return out, nil
}

var slotRE = regexp.MustCompile(`\{\{\s*([^{}\r\n]{1,160}?)\s*\}\}`)

func render(s string, get func(string) (string, error)) (string, error) {
	var b strings.Builder
	pos := 0
	matches := slotRE.FindAllStringSubmatchIndex(s, 33)
	if len(matches) > 32 {
		return "", core.Bad("模板不能超过 32 个变量")
	}
	for _, m := range matches {
		raw := s[pos:m[0]]
		if strings.Contains(raw, "{{") || strings.Contains(raw, "}}") {
			return "", core.Bad("模板符号不配对")
		}
		b.WriteString(raw)
		v, e := get(strings.TrimSpace(s[m[2]:m[3]]))
		if e != nil {
			return "", e
		}
		b.WriteString(v)
		pos = m[1]
		if b.Len() > 65536 {
			return "", core.Bad("生成结果超过 64 KiB")
		}
	}
	if strings.Contains(s[pos:], "{{") || strings.Contains(s[pos:], "}}") {
		return "", core.Bad("模板符号不配对")
	}
	b.WriteString(s[pos:])
	if b.Len() > 65536 {
		return "", core.Bad("生成结果超过 64 KiB")
	}
	return b.String(), nil
}
func (n Node) Task(values map[string]string) (string, error) {
	q, e := render(n.Question, func(k string) (string, error) {
		if strings.HasPrefix(k, "inputs.") {
			if v, ok := values[k[7:]]; ok {
				return v, nil
			}
		}
		return "", core.Bad("员工提问只能使用已声明的 inputs.参数 或批量 item")
	})
	if e != nil {
		return "", e
	}
	if !core.Text(q, 500) {
		return "", core.Bad("展开后的员工任务须为 500 字以内的单行文本")
	}
	return q, nil
}

type Value struct {
	Text  string
	Total core.Row
}
type Context struct {
	Values  map[string]string
	Spec    Spec
	Outputs map[string]Value
	FlowID  int64
	At      time.Time
	Check   bool
}

func (c Context) collect(n Node) string {
	var lines []string
	for _, k := range n.Needs {
		if t := c.Outputs[k].Text; t != "" {
			lines = append(lines, t)
		}
	}
	s := strings.Join(lines, "\n\n---\n\n")
	if len(s) > 64000 {
		return string([]rune(s)[:min(15000, utf8.RuneCountInString(s))]) + "…"
	}
	return s
}
func (c Context) lookup(n Node, k string) (any, error) {
	switch k {
	case "input":
		return c.collect(n), nil
	case "now":
		return c.At.In(config.Shanghai).Format("2006-01-02 15:04"), nil
	case "flow.id":
		return float64(c.FlowID), nil
	}
	parts := strings.Split(k, ".")
	if len(parts) == 2 && parts[0] == "inputs" {
		for _, p := range c.Spec.Inputs {
			if p.Key == parts[1] {
				s := c.Values[p.Key]
				switch p.Type {
				case "number":
					return strconv.ParseFloat(s, 64)
				case "bool":
					return s == "true", nil
				}
				return s, nil
			}
		}
	}
	if len(parts) >= 3 && parts[0] == "outputs" && slices.Contains(n.Needs, parts[1]) {
		out, exists := c.Outputs[parts[1]]
		if len(parts) == 3 && parts[2] == "text" {
			return out.Text, nil
		}
		if len(parts) == 4 && parts[2] == "total" && core.MetricKey.MatchString(parts[3]) {
			if c.Check {
				for _, v := range c.Spec.Nodes {
					if v.Key == parts[1] && v.SourceID != nil {
						return float64(1), nil
					}
				}
			} else if exists {
				if v, ok := out.Total[parts[3]].(float64); ok {
					return v, nil
				}
			}
		}
	}
	return nil, core.Bad("变量未声明、未直接连接或没有可用的指标值")
}
func (c Context) Compose(n Node) (string, error) {
	if n.Kind != "compose" {
		return c.collect(n), nil
	}
	raw, err := render(n.Template, func(expr string) (string, error) {
		parts := strings.Split(expr, "|")
		v, e := c.lookup(n, strings.TrimSpace(parts[0]))
		if e != nil {
			return "", e
		}
		for _, part := range parts[1:] {
			filter := strings.TrimSpace(part)
			switch filter {
			case "length":
				v = utf8.RuneCountInString(fmt.Sprint(v))
			case "lower":
				v = strings.ToLower(fmt.Sprint(v))
			case "upper":
				v = strings.ToUpper(fmt.Sprint(v))
			case "toJson":
				v = core.JSON(v)
			default:
				if strings.HasPrefix(filter, "default(") && strings.HasSuffix(filter, ")") {
					d, e := strconv.Unquote(filter[8 : len(filter)-1])
					if e != nil {
						return "", core.Bad("默认值请使用双引号")
					}
					if v == "" {
						v = d
					}
				} else {
					return "", core.Bad("不支持此变量过滤器")
				}
			}
		}
		return fmt.Sprint(v), nil
	})
	if err != nil {
		return "", err
	}
	if n.JSON && !validJSON(raw) {
		return "", core.Bad("组合结果不是有效的 JSON 对象或数组")
	}
	return raw, nil
}
