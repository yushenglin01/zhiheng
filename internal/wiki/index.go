// Package wiki builds an extractive graph from a caller-authorized set.
// No copy of the text is stored. Every claim stays tied to its source.
package wiki

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type Passage struct {
	Citation int    `json:"citation"`
	Quote    string `json:"quote"`
}
type Page struct {
	Key      string    `json:"key"`
	Title    string    `json:"title"`
	Kind     string    `json:"kind"`
	Evidence []Passage `json:"evidence"`
	Links    []string  `json:"links"`
	Incoming []string  `json:"incoming"`
	Broken   []string  `json:"broken"`
	Note     string    `json:"note,omitempty"`
}
type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Label    string `json:"label"`
	Citation int    `json:"citation"`
}
type Index struct {
	Pages   []Page `json:"pages"`
	Edges   []Edge `json:"edges"`
	Clipped bool   `json:"clipped"`
}
type transform struct {
	key, name string
	match     *regexp.Regexp
}

var rules = []transform{
	{"overview", "概览", nil},
	{"glossary", "术语口径", regexp.MustCompile("定义|口径|\u6307的是|计算|公式|是指|单位|指[：:]|=")},
	{"procedure", "操作流程", regexp.MustCompile("步骤|先|再|后续|最后|流程|提交|审批|操作|依次")},
	{"risk", "风险与例外", regexp.MustCompile("风险|不能|不得|禁止|除外|例外|不应|告警|注意|异常|失败")},
	{"figures", "关键数据", regexp.MustCompile("[0-9]+([.][0-9]+)?[%％万亿元次笔年月天日个]?")},
	{"decisions", "决策纪要", regexp.MustCompile("决议|决定|结论|同意|负责|截止|确认|执行|要求|待办")},
	{"faq", "常见问题", regexp.MustCompile("[?？]|如何|为什么|问[：:]|答[：:]|是否|怎么办|常见")},
}
var segment = regexp.MustCompile(`[^。！？\r\n]+[。！？]?`)
var terms = regexp.MustCompile(`\[\[([^\[\]\r\n]{1,50})\]\]|【([^【】\r\n]{1,50})】|#([\p{Han}a-zA-Z0-9_-]{2,36})|\b([A-Z][A-Z0-9]{1,12})\b`)
var relations = regexp.MustCompile(`\[\[([^\[\]\r\n]{1,50})\]\]\s*(依赖|包含|属于|负责|影响|引用|替代|关联|来源于|由|归属)\s*\[\[([^\[\]\r\n]{1,50})\]\]`)
var wikilink = regexp.MustCompile(`\[\[([^\[\]\r\n]{1,80})\]\]`)
var cite = regexp.MustCompile(`\[([0-9]+)\]`)

func unique(v []string, k string) []string {
	if slices.Contains(v, k) {
		return v
	}
	return append(v, k)
}
func normalize(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func add(p *Page, c int, s string) {
	if len(p.Evidence) >= 24 {
		return
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 430 {
		s = string([]rune(s)[:430])
	}
	q := Passage{c, s}
	if q.Quote != "" && !slices.Contains(p.Evidence, q) {
		p.Evidence = append(p.Evidence, q)
	}
}
func ValidateNote(s string, sources int) error {
	if strings.ContainsRune(s, 0) || utf8.RuneCountInString(s) > 6000 {
		return core.Bad("页面补充说明不能超过 6000 字")
	}
	for _, m := range cite.FindAllStringSubmatch(s, -1) {
		n, e := strconv.Atoi(m[1])
		if e != nil || n < 1 || n > sources {
			return core.Bad("补充说明使用了无效的来源编号")
		}
	}
	if len(wikilink.FindAllString(s, 33)) > 32 {
		return core.Bad("每页最多关联 32 个条目")
	}
	return nil
}
func Build(docs []store.Document, focus string, custom map[string]string) Index {
	return buildWithAliases(docs, focus, custom, nil)
}
func buildWithAliases(docs []store.Document, focus string, custom map[string]string, aliases map[string]alias) Index {
	canonical := func(v string) string {
		if a, ok := aliases[normalize(v)]; ok {
			return a.entry.Name
		}
		return v
	}
	out := Index{Edges: []Edge{}}
	position := map[string]int{}
	byTitle := map[string]string{}
	create := func(k, title, kind string) {
		position[k] = len(out.Pages)
		out.Pages = append(out.Pages, Page{Key: k, Title: title, Kind: kind, Evidence: []Passage{}, Note: custom[k], Links: []string{}, Incoming: []string{}, Broken: []string{}})
		if _, ok := byTitle[normalize(title)]; !ok {
			byTitle[normalize(title)] = k
		}
	}
	for _, r := range rules {
		create(r.key, r.name, "template")
	}
	for _, d := range docs {
		create("doc/"+fmt.Sprint(d.ID), d.Title, "source")
	}
	termKey := func(s string) string { return "term/" + normalize(canonical(s)) }
	connected := map[[3]string]bool{}
	connect := func(src, dest, label string, n int) {
		i, ok := position[src]
		if !ok {
			return
		}
		j, ok := position[dest]
		if !ok || i == j {
			return
		}
		key := [3]string{src, dest, label}
		if connected[key] {
			return
		}
		if len(out.Edges) >= 600 {
			out.Clipped = true
			return
		}
		connected[key] = true
		out.Edges = append(out.Edges, Edge{From: src, To: dest, Label: label, Citation: n})
		out.Pages[i].Links = unique(out.Pages[i].Links, dest)
		out.Pages[j].Incoming = unique(out.Pages[j].Incoming, src)
	}
	for i, d := range docs {
		c := i + 1
		key := "doc/" + fmt.Sprint(d.ID)
		summary := agent.Passage(d.Body, focus)
		add(&out.Pages[0], c, summary)
		connect("overview", key, "引用", c)
		add(&out.Pages[position[key]], c, summary)
		lines := segment.FindAllString(d.Title+"\n"+d.Body, 1001)
		if len(lines) > 1000 {
			lines = lines[:1000]
			out.Clipped = true
		}
		seen := [7]int{}
		for lineNo, line := range lines {
			if lineNo != 0 {
				for r := 1; r < len(rules); r++ {
					if seen[r] < 2 && rules[r].match.MatchString(line) {
						add(&out.Pages[r], c, line)
						seen[r]++
						connect(rules[r].key, key, "引用", c)
					}
				}
			}
			for _, m := range terms.FindAllStringSubmatch(line, 24) {
				name := canonical(strings.TrimSpace(strings.Join(m[1:], "")))
				if !core.Text(name, 50) {
					continue
				}
				k := termKey(name)
				if _, ok := position[k]; !ok {
					if len(out.Pages) >= 128 {
						out.Clipped = true
						continue
					}
					create(k, name, "entity")
				}
				if lineNo != 0 {
					add(&out.Pages[position[k]], c, line)
				} else {
					add(&out.Pages[position[k]], c, d.Title)
				}
				connect(key, k, "提及", c)
			}
			for _, m := range relations.FindAllStringSubmatch(line, 16) {
				connect(termKey(m[1]), termKey(m[3]), m[2], c)
			}
		}
	}
	for i, p := range out.Pages {
		for _, m := range wikilink.FindAllStringSubmatch(p.Note, 32) {
			k, ok := byTitle[normalize(m[1])]
			if !ok {
				out.Pages[i].Broken = unique(out.Pages[i].Broken, strings.TrimSpace(m[1]))
				continue
			}
			connect(p.Key, k, "参见", 0)
		}
	}
	sort.SliceStable(out.Pages[len(rules)+len(docs):], func(i, j int) bool {
		start := len(rules) + len(docs)
		return len(out.Pages[start+i].Incoming) > len(out.Pages[start+j].Incoming)
	})
	return out
}
func (index Index) Find(key string) (Page, bool) {
	for _, p := range index.Pages {
		if p.Key == key {
			return p, true
		}
	}
	return Page{}, false
}

// Markdown exports contain the cited original sentences, not private notes.
func (p Page) Markdown(docs []store.Document) string {
	b := strings.Builder{}
	used := map[int]bool{}
	for _, v := range p.Evidence {
		if v.Citation < 1 || v.Citation > len(docs) {
			continue
		}
		fmt.Fprintf(&b, "- [%d] %s\n", v.Citation, escape(v.Quote))
		used[v.Citation] = true
	}
	b.WriteString("\n## 来源\n")
	for i, d := range docs {
		if used[i+1] {
			fmt.Fprintf(&b, "\n[%d] %s · v%d\n", i+1, escape(d.Title), d.Revision)
		}
	}
	return b.String()
}
func escape(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\r", " ", "\n", " ", "[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;", "!", "\\!", "*", "\\*", string(rune(96)), "\\"+string(rune(96)), ":", "&#58;").Replace(s)
}
