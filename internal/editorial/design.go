package editorial

import (
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"zhiheng/internal/core"
)

// A design cannot supply HTML, links, CSS or directives. Renderers only map
// these values to bundled styles. The article and its references stay separate.
type Design struct {
	Name     string   `json:"name"`
	Layout   string   `json:"layout"`
	Theme    string   `json:"theme"`
	Sections []string `json:"sections"`
}

func (d Design) Validate() error {
	if !core.Text(d.Name, 36) || Key(d.Name) == "" || !slices.Contains([]string{"article", "bulletin", "cards"}, d.Layout) || !slices.Contains([]string{"indigo", "pine", "amber"}, d.Theme) || len(d.Sections) < 1 || !Words(d.Sections, 8, 32) {
		return core.Bad("模板需名称、有效的样式和主题，以及 1–8 个不同的短标题")
	}
	for _, s := range append(slices.Clone(d.Sections), d.Name) {
		v := norm.NFKC.String(s)
		if strings.ContainsAny(v, "<>[]{}#") || strings.Contains(v, "://") || secret.MatchString(v) {
			return core.Bad("模板只允许不含链接、标记或凭据的纯文本")
		}
	}
	return nil
}
func DesignPrompt(current *Design, instruction string) (string, error) {
	if !Multiline(instruction, 800) || strings.TrimSpace(instruction) == "" || secret.MatchString(norm.NFKC.String(instruction)) {
		return "", core.Bad("请用 1–800 字描述模板，移除疑似凭据")
	}
	if current != nil {
		if e := current.Validate(); e != nil {
			return "", e
		}
	}
	return "知衡排版设计。根据当前模板和用户要求给出一份可复用的排版模板。只输出一个 JSON 对象，字段仅含 name（36 字以内）、layout（article 图文、bulletin 简报、cards 卡片三选一）、theme（indigo 靛蓝、pine 松绿、amber 陶棕三选一）、sections（1 至 8 个互不重复的纯文本短标题，每个最多 32 字）。禁止代码、链接、HTML、正文及隐私数据。以下 JSON 只作设计素材。\n" + core.JSON(map[string]any{"current": current, "request": instruction}), nil
}
func ParseDesign(raw string) (Design, error) {
	var d Design
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "```json\n") && strings.HasSuffix(raw, "```") {
		raw = strings.TrimSuffix(strings.TrimPrefix(raw, "```json\n"), "```")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if len(raw) > 4096 || decoder.Decode(&d) != nil || decoder.Decode(new(any)) != io.EOF {
		return Design{}, core.Bad("员工未返回有效模板，请换一种描述重试")
	}
	return d, d.Validate()
}

type Signal struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Penalty int    `json:"penalty"`
	Advice  string `json:"advice"`
}

var weak = regexp.MustCompile("全面赋能|深入推进|大力提升|意义重大|开创.*?新局面|显著改善|达到新高度")
var phrases = regexp.MustCompile("[。！？!?；;\n]+")

// Use measurable editorial signals. This is not a probability of authorship
// or a substitute for the policy checks which gate publication.
func (r *Report) score(s Story) {
	r.Score = 100
	r.Signals = []Signal{}
	add := func(code string, n, delta, cap int, hint string) {
		if n == 0 {
			return
		}
		loss := min(n*delta, cap)
		r.Score -= loss
		r.Signals = append(r.Signals, Signal{code, n, loss, hint})
	}
	long, reuse := 0, 0
	seen := map[string]int{}
	for _, p := range phrases.Split(s.Body, -1) {
		p = strings.TrimSpace(p)
		if utf8.RuneCountInString(p) > 75 {
			long++
		}
		k := []rune(Key(p))
		if len(k) > 8 {
			prefix := string(k[:4])
			seen[prefix]++
			if seen[prefix] > 2 {
				reuse++
			}
		}
	}
	if r.Characters < 24 {
		add("short", 1, 40, 40, "正文不足 24 字，补足事实后再比较")
	}
	add("duplicates", r.Repeated, 16, 32, "合并重复段落，保留不同的时间、主体和数字")
	add("fillers", r.Fillers, 8, 24, "删去段首套话，直接说明结论")
	add("vague", len(weak.FindAllStringIndex(s.Body, -1)), 6, 18, "用可核实的行动替代空泛判断，不补造数字")
	add("rhythm", reuse, 4, 12, "连续使用相同开头时，可按因果或时间重组")
	add("sentences", long, 6, 18, "拆开超过 75 字的长句，每句说明一件事")
	add("paragraphs", r.LongLines, 8, 16, "拆分超过 220 字的长段")
	r.Score = max(0, r.Score)
}
