package workflow

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/core"
)

type Diagnostic struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}
type inspector struct {
	d            *json.Decoder
	text         string
	lines        map[string]int
	issues       []Diagnostic
	cursor, line int
}

func (v *inspector) add(path, msg string) {
	if len(v.issues) < 60 {
		v.issues = append(v.issues, Diagnostic{Path: path, Message: msg, Line: v.lines[path]})
	}
}
func (v *inspector) value(path string, t reflect.Type, depth int) error {
	if depth > 12 || len(v.lines) > 8000 {
		return core.Bad("工作流结构过于复杂")
	}
	token, e := v.d.Token()
	if e != nil {
		return e
	}
	offset := int(v.d.InputOffset())
	v.line += strings.Count(v.text[v.cursor:offset], "\n")
	v.cursor = offset
	v.lines[path] = v.line + 1
	if t != nil && t.Kind() == reflect.Pointer {
		if token == nil {
			return nil
		}
		t = t.Elem()
	}
	if token == nil && t != nil && t.Kind() == reflect.Slice {
		return nil
	}
	if sep, ok := token.(json.Delim); ok {
		if sep == '{' {
			named := map[string]reflect.Type{}
			if t != nil {
				if t.Kind() != reflect.Struct {
					v.add(path, "此处不接收对象")
				} else {
					for i := range t.NumField() {
						f := t.Field(i)
						name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
						if name != "" && name != "-" {
							named[name] = f.Type
						}
					}
				}
			}
			seen := map[string]bool{}
			for v.d.More() {
				token, e := v.d.Token()
				if e != nil {
					return e
				}
				key, ok := token.(string)
				if !ok || len(key) > 96 {
					return core.Bad("JSON 属性无效")
				}
				next := path + "." + key
				if e = v.value(next, named[key], depth+1); e != nil {
					return e
				}
				if seen[key] {
					v.add(next, "属性重复")
				}
				if t != nil && named[key] == nil {
					v.add(next, "未定义的属性")
				}
				seen[key] = true
			}
		} else {
			var item reflect.Type
			if t != nil {
				if t.Kind() == reflect.Slice {
					item = t.Elem()
				} else {
					v.add(path, "此处不接收数组")
				}
			}
			for i := 0; v.d.More(); i++ {
				if e = v.value(fmt.Sprintf("%s[%d]", path, i), item, depth+1); e != nil {
					return e
				}
			}
		}
		_, e = v.d.Token()
		return e
	}
	if t != nil {
		if token == nil {
			v.add(path, "不能为 null")
		} else {
			raw, _ := json.Marshal(token)
			if json.Unmarshal(raw, reflect.New(t).Interface()) != nil {
				v.add(path, "字段类型不匹配，应为 "+t.Kind().String())
			}
		}
	}
	return nil
}

// Inspect collects independent, actionable field errors. Compile remains the
// authority for graph expansion, dependencies and expression semantics.
func Inspect(raw string) (Spec, []Diagnostic) {
	var s Spec
	if len(raw) > 160<<10 {
		return s, []Diagnostic{{Path: "$", Message: "定义上限为 160 KiB"}}
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	v := inspector{d: d, text: raw, issues: []Diagnostic{}, lines: map[string]int{}}
	if e := v.value("$", reflect.TypeFor[Spec](), 0); e != nil {
		offset := int(d.InputOffset())
		if j, ok := e.(*json.SyntaxError); ok {
			offset = int(j.Offset)
		}
		return s, []Diagnostic{{Path: "$", Message: "JSON 语法错误或结构超限，请检查引号、逗号和括号", Line: strings.Count(raw[:min(offset, len(raw))], "\n") + 1}}
	}
	if _, e := d.Token(); e != io.EOF {
		v.add("$", "只允许一个完整的工作流对象")
	}
	if len(v.issues) > 0 {
		return s, v.issues
	}
	if json.Unmarshal([]byte(raw), &s) != nil {
		v.add("$", "定义格式无效")
		return s, v.issues
	}
	if !core.Text(s.Name, 48) {
		v.add("$.name", "填写 1 至 48 字的名称")
	}
	if s.Note != "" && !core.Text(s.Note, 240) {
		v.add("$.note", "说明不得超过 240 字")
	}
	if len(s.Nodes) == 0 || len(s.Nodes) > 48 {
		v.add("$.nodes", "需要 1 至 48 个节点")
	}
	if _, e := s.Schedule.Next(time.Now()); e != nil {
		_, msg := core.Public(e)
		v.add("$.schedule", msg)
	}
	inputs := map[string]bool{}
	for i, p := range s.Inputs {
		k := fmt.Sprintf("$.inputs[%d]", i)
		if !nodeKey.MatchString(p.Key) || inputs[p.Key] || p.Key == "constructor" || p.Key == "prototype" {
			v.add(k+".key", "输入标识应合法且唯一")
		}
		if !core.Text(p.Name, 32) {
			v.add(k+".name", "请填写参数名称")
		}
		if e := p.check(p.Default); e != nil {
			_, msg := core.Public(e)
			v.add(k+".default", msg)
		}
		inputs[p.Key] = true
	}
	names := map[string]bool{}
	for i, n := range s.Nodes {
		k := fmt.Sprintf("$.nodes[%d]", i)
		if !nodeKey.MatchString(n.Key) || names[n.Key] {
			v.add(k+".key", "标识须唯一，以小写字母开头，只含小写字母、数字或下划线")
		}
		names[n.Key] = true
		if !core.Text(n.Name, 40) {
			v.add(k+".name", "填写 1 至 40 字的节点名称")
		}
		if n.Kind != "agent" && len(n.Needs) == 0 {
			v.add(k+".needs", "设置前置依赖")
		}
		switch n.Kind {
		case "agent":
			if n.AgentID <= 0 {
				v.add(k+".agentId", "请选择获准运行的员工")
			}
			if n.SkillID <= 0 {
				v.add(k+".skillId", "请选择该员工的技能")
			}
			if !core.Text(n.Question, 500) {
				v.add(k+".question", "填写 1 至 500 字的单行问题")
			}
			if n.SourceID != nil && *n.SourceID <= 0 {
				v.add(k+".sourceId", "数据源编号必须为正数")
			}
			if len(n.Each) > 0 && !strings.Contains(n.Question, "{{item}}") {
				v.add(k+".question", "批量步骤需要 {{item}} 占位符")
			}
		case "compose":
			if strings.TrimSpace(n.Template) == "" || len(n.Template) > 4096 {
				v.add(k+".template", "填写 4 KiB 以内的模板")
			}
		case "delay":
			if n.Delay < 1 || n.Delay > 3600 {
				v.add(k+".delay", "等待时间为 1 至 3600 秒")
			}
		case "write_memory":
			if n.AgentID < 1 {
				v.add(k+".agentId", "请指定员工")
			}
			if !core.Text(n.Section, 48) {
				v.add(k+".section", "请指定记录章节")
			}
			if !slices.Contains([]string{"append", "overwrite", "replace_section", "upsert_kv"}, n.Strategy) {
				v.add(k+".strategy", "请指定有效更新方式")
			}
		case "gate":
			if !core.Text(n.Metric, 64) {
				v.add(k+".metric", "请指定指标")
			}
			if !slices.Contains([]string{"gt", "gte", "lt", "lte"}, n.Operator) {
				v.add(k+".operator", "请选择比较方式")
			}
			if n.Value == nil {
				v.add(k+".value", "请填写阈值")
			}
		case "condition":
			if strings.TrimSpace(n.Expression) == "" {
				v.add(k+".expression", "请输入条件表达式")
			}
		case "approval", "delivery", "merge":
		default:
			v.add(k+".kind", "不支持的节点类型")
		}
	}
	for i, n := range s.Nodes {
		for j, key := range n.Needs {
			if !names[key] || key == n.Key || slices.Contains(n.Needs[:j], key) {
				v.add(fmt.Sprintf("$.nodes[%d].needs[%d]", i, j), "依赖不存在、指向自己或重复")
			}
		}
	}
	if len(v.issues) == 0 {
		if _, e := s.Compile(); e != nil {
			_, msg := core.Public(e)
			v.add("$.nodes", msg)
		}
	}
	return s, v.issues
}
