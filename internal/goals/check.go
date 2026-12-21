// Package goals evaluates explicit evidence, never a model's completion flag.
package goals

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"zhiheng/internal/core"
)

type Check struct {
	Revision int64    `json:"revision"`
	Kind     string   `json:"kind"`
	Contains string   `json:"contains,omitempty"`
	Slot     string   `json:"slot,omitempty"`
	Fields   []string `json:"fields,omitempty"`
}

var key = regexp.MustCompile("^[a-z][a-z0-9_-]{0,63}$")

func (c Check) Hint() string {
	switch c.Kind {
	case "json":
		return "仅返回 JSON 对象，以下顶层字段必需且不为 null " + core.JSON(c.Fields)
	case "contains":
		return "须包含 " + c.Contains
	}
	return ""
}
func (c Check) Valid() error {
	if c.Kind == "json" {
		if !key.MatchString(c.Slot) || len(c.Fields) < 1 || len(c.Fields) > 16 {
			return core.Bad("请填写 JSON 槽位和 1 至 16 个必需字段")
		}
		for i, x := range c.Fields {
			if !core.Text(x, 128) || slices.Contains(c.Fields[:i], x) {
				return core.Bad("JSON 顶层字段无效或重复")
			}
		}
	} else if c.Slot != "" || len(c.Fields) > 0 {
		return core.Bad("仅 JSON 验收支持字段设置")
	}
	if !slices.Contains([]string{"json", "contains", "answer", "manual"}, c.Kind) || c.Kind == "contains" && !core.Text(c.Contains, 120) || c.Kind != "contains" && c.Contains != "" {
		return core.Bad("请核实验收条件")
	}
	return nil
}

// Decode top-level members directly: encoding/json otherwise accepts duplicate
// keys and the last occurrence could silently override an earlier field.
func object(data []byte) (map[string]bool, bool) {
	if len(data) > 1<<20 {
		return nil, false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	tok, e := d.Token()
	if e != nil || tok != json.Delim('{') {
		return nil, false
	}
	out := map[string]bool{}
	for d.More() {
		t, e := d.Token()
		k, ok := t.(string)
		if !ok || e != nil {
			return nil, false
		}
		if _, seen := out[k]; seen {
			return nil, false
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, false
		}
		out[k] = string(v) != "null"
	}
	if end, e := d.Token(); e != nil || end != json.Delim('}') {
		return nil, false
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, false
	}
	return out, true
}

// ArtifactObject checks syntax independently of the current acceptance rules.
func ArtifactObject(data []byte) bool {
	if len(data) > 32000 {
		return false
	}
	_, ok := object(data)
	return ok
}
func (c Check) Assess(text string, data []byte) (bool, string) {
	if c.Valid() != nil {
		return false, "验收条件无效"
	}
	if text == "" && len(data) == 0 {
		return false, "没有可核对的结果"
	}
	switch c.Kind {
	case "contains":
		if !strings.Contains(strings.ToLower(text), strings.ToLower(c.Contains)) {
			return false, "结果缺少指定内容"
		}
		return true, "已匹配指定内容"
	case "json":
		fields, ok := object(data)
		if !ok {
			return false, "产物须为唯一、有效的 JSON 对象"
		}
		for _, k := range c.Fields {
			if !fields[k] {
				return false, "必需字段缺失或为空值 · " + k
			}
		}
		return true, "已核对全部 JSON 字段"
	case "manual":
		return true, "已有输出，等待发起人验收"
	default:
		return true, "已记录有效输出"
	}
}
