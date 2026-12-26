package agent

import (
	"regexp"
	"slices"
	"sort"
	"strings"

	"zhiheng/internal/core"
)

// Choices come exclusively from the authorized catalog. Never echo a model's
// free-form clarification or a hidden metric's name back to a caller.
type Choice struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
	Unit string `json:"unit,omitempty"`
}
type Clarification struct {
	Term    string   `json:"term"`
	Prompt  string   `json:"prompt"`
	Options []Choice `json:"options"`
}
type Terms struct {
	Question   string
	Metrics    []string
	Dimensions []string
	Clarify    *Clarification
}

func (c *Clarification) Error() error {
	names := []string{}
	for _, item := range c.Options {
		names = append(names, item.Name)
	}
	if len(names) == 0 {
		return core.Bad(c.Prompt)
	}
	return core.Bad(c.Prompt + " " + strings.Join(names, " / "))
}

// Keep common spaces in multi-word aliases optional, without joining unrelated
// surrounding words. A boundary only applies to an ASCII word character.
func termPattern(value string) string {
	word := func(v byte) bool { return v >= 'a' && v <= 'z' || v >= '0' && v <= '9' || v == '_' }
	var out strings.Builder
	if word(value[0]) {
		out.WriteString(`\b`)
	}
	start := 0
	for i := 1; i < len(value); i++ {
		if (value[i-1] < 128) != (value[i] < 128) || value[i-1] == ' ' {
			out.WriteString(regexp.QuoteMeta(strings.TrimSpace(value[start:i])))
			out.WriteString(`\s*`)
			start = i
		}
	}
	out.WriteString(regexp.QuoteMeta(strings.TrimSpace(value[start:])))
	if word(value[len(value)-1]) {
		out.WriteString(`\b`)
	}
	return out.String()
}

// Match longest terms first. A confirmed name like "退款后净收入" must never
// trigger a second question about its suffix "收入".
func ResolveTerms(question string, s core.Spec, answers map[string]string) (Terms, error) {
	out := Terms{Question: question}
	byWord := map[string][]Choice{}
	spelling := map[string]string{}
	words := []string{}
	add := func(word string, c Choice) {
		label := strings.ToLower(strings.Join(strings.Fields(word), " "))
		word = compact(word)
		if word == "" {
			return
		}
		if byWord[word] == nil {
			words = append(words, word)
		}
		if len(label) > len(spelling[word]) {
			spelling[word] = label
		}
		if !slices.ContainsFunc(byWord[word], func(v Choice) bool { return v.Key == c.Key }) {
			byWord[word] = append(byWord[word], c)
		}
	}
	for _, m := range s.Metrics {
		choice := Choice{Key: m.Key, Name: m.Name, Note: m.Note, Unit: m.Unit}
		for _, word := range append(core.Aliases(m.Aliases), m.Name) {
			add(word, choice)
		}
	}
	for _, d := range s.Dimensions {
		choice := Choice{Key: d.Key, Name: d.Name}
		for _, word := range append(core.Aliases(d.Aliases), d.Name) {
			add(word, choice)
		}
	}
	if len(words) == 0 || len(answers) > 16 {
		return out, core.Bad("请检查可用指标和口径选项")
	}
	sort.SliceStable(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	patterns := make([]string, 0, len(words))
	for _, name := range words {
		patterns = append(patterns, termPattern(spelling[name]))
	}
	re, e := regexp.Compile("(?i)" + strings.Join(patterns, "|"))
	if e != nil {
		return out, core.Bad("业务别名过多，请简化词典")
	}
	used := map[string]bool{}
	var invalid bool
	var expanded strings.Builder
	end := 0
	for _, where := range re.FindAllStringIndex(question, -1) {
		if where[0] < end {
			continue
		}
		expanded.WriteString(question[end:where[0]])
		value := question[where[0]:where[1]]
		end = where[1]
		k := compact(value)
		options := byWord[k]
		if len(options) == 0 {
			expanded.WriteString(value)
			continue
		}
		selected := options[0]
		if len(options) > 1 {
			answer, ok := answers[k]
			if !ok {
				if out.Clarify == nil {
					out.Clarify = &Clarification{Term: k, Prompt: "「" + value + "」按哪个口径统计？", Options: options}
				}
				expanded.WriteString(value)
				continue
			}
			i := slices.IndexFunc(options, func(o Choice) bool { return o.Key == answer })
			if i < 0 {
				invalid = true
				continue
			}
			selected = options[i]
			used[k] = true
		}
		expanded.WriteString(selected.Name)
		if _, ok := s.Metric(selected.Key); ok {
			if !slices.Contains(out.Metrics, selected.Key) {
				out.Metrics = append(out.Metrics, selected.Key)
			}
		} else {
			if !slices.Contains(out.Dimensions, selected.Key) {
				out.Dimensions = append(out.Dimensions, selected.Key)
			}
			// The right-hand side is data, never a term, even when a channel
			// or product happens to have the same name as a metric.
			if literal := valueAfterDimension.FindString(question[end:]); literal != "" {
				expanded.WriteString(literal)
				end += len(literal)
			}
		}
	}
	expanded.WriteString(question[end:])
	out.Question = expanded.String()
	if invalid || len(used) != len(answers) {
		return out, core.Bad("口径选项与当前问题或权限不一致，请重新生成")
	}
	return out, nil
}
func (t Terms) Check(keys []string) error {
	for _, key := range t.Metrics {
		if !slices.Contains(keys, key) {
			return core.Bad("生成结果未覆盖已指定的指标，请核对口径后重试")
		}
	}
	return nil
}
