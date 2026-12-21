// Package editorial contains the intranet editorial policy. Manuscripts are
// plain text. A renderer may interpret heading markers but never author HTML.
package editorial

import (
	"fmt"
	"golang.org/x/text/unicode/norm"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"zhiheng/internal/core"
)

type Citation struct {
	ID       int64 `json:"id"`
	Revision int64 `json:"revision"`
}
type Illustration struct {
	ID    int64  `json:"id"`
	After int    `json:"after"`
	Alt   string `json:"alt"`
}
type Story struct {
	Topic    string         `json:"topic"`
	Title    string         `json:"title"`
	Summary  string         `json:"summary"`
	Body     string         `json:"body"`
	Audience string         `json:"audience"`
	Layout   string         `json:"layout"`
	Theme    string         `json:"theme"`
	Tags     []string       `json:"tags"`
	Sources  []Citation     `json:"sources"`
	Images   []Illustration `json:"images"`
}
type Preferences struct {
	Voice  string   `json:"voice"`
	Reader string   `json:"reader"`
	Topics []string `json:"topics"`
	Avoid  []string `json:"avoid"`
}
type Report struct {
	Score      int      `json:"score"`
	Signals    []Signal `json:"signals"`
	Blocks     []string `json:"blocks"`
	Warnings   []string `json:"warnings"`
	Characters int      `json:"characters"`
	Paragraphs int      `json:"paragraphs"`
	Repeated   int      `json:"repeated"`
	LongLines  int      `json:"longLines"`
	Fillers    int      `json:"fillers"`
}

func Key(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFKC.String(text))
}
func optional(s string, max int) bool { return s == "" || core.Text(s, max) }
func Words(l []string, max, size int) bool {
	if len(l) > max {
		return false
	}
	seen := map[string]bool{"": true}
	for _, s := range l {
		k := Key(s)
		if !core.Text(s, size) || seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}
func (p Preferences) Valid() bool {
	return optional(p.Voice, 120) && optional(p.Reader, 72) && Words(p.Topics, 12, 36) && Words(p.Avoid, 40, 32)
}
func Multiline(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, func(ch rune) bool {
		return ch != '\n' && unicode.IsControl(ch) || ch >= 0x202a && ch <= 0x202e || ch >= 0x2066 && ch <= 0x2069
	}) == -1
}
func (s Story) Lines() []string {
	out := []string{}
	for _, line := range strings.Split(s.Body, "\n") {
		if l := strings.TrimSpace(line); l != "" {
			out = append(out, l)
		}
	}
	return out
}
func (s *Story) Clean() error {
	s.Title = strings.TrimSpace(s.Title)
	s.Topic = strings.TrimSpace(s.Topic)
	s.Summary = strings.TrimSpace(s.Summary)
	s.Body = strings.TrimSpace(strings.ReplaceAll(s.Body, "\r\n", "\n"))
	if !core.Text(s.Title, 80) || Key(s.Title) == "" || !optional(s.Topic, 100) || !optional(s.Summary, 240) || !Multiline(s.Body, 12000) || len(s.Lines()) > 160 {
		return core.Bad("标题需 1–80 字，选题最多 100 字，摘要最多 240 字，正文最多 12000 字和 160 段")
	}
	if !slices.Contains([]string{"department", "workspace"}, s.Audience) || !slices.Contains([]string{"article", "bulletin", "cards"}, s.Layout) || !slices.Contains([]string{"indigo", "pine", "amber"}, s.Theme) {
		return core.Bad("请选择发布范围和排版样式")
	}
	if !Words(s.Tags, 8, 18) || len(s.Sources) > 8 || len(s.Images) > 4 {
		return core.Bad("最多 8 个不同的短标签、8 条来源、4 张配图")
	}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	if s.Images == nil {
		s.Images = []Illustration{}
	}
	if s.Sources == nil {
		s.Sources = []Citation{}
	}
	seen := map[int64]bool{}
	for _, r := range s.Sources {
		if r.ID < 1 || r.Revision < 1 || seen[r.ID] {
			return core.Bad("来源有重复或缺少版本")
		}
		seen[r.ID] = true
	}
	seen = map[int64]bool{}
	at := map[int]bool{}
	for _, v := range s.Images {
		if v.ID < 1 || seen[v.ID] || v.After < 0 || v.After > 160 || at[v.After] || !core.Text(v.Alt, 100) {
			return core.Bad("请核对配图、位置和说明，每处只能放一张图")
		}
		seen[v.ID] = true
		at[v.After] = true
	}
	return nil
}

var secret = regexp.MustCompile(`(?i)(?:bearer[\t ]+[a-z0-9._+-]{8,}|(?:postgres(?:ql)?|mysql)://|https?://[^ /\n]*:[^ /\n]*@|(?:api[_-]?key|password|密码|令牌|access_token)[\t ]*[:：=][\t ]*[^ \n]{3,}|-----BEGIN [A-Z ]*PRIVATE KEY-----|whsec_[a-z0-9+/]{16,}|(?:ze_|zhbind-)[a-z0-9]{16,})`)
var fillers = []string{"众所周知", "毋庸置疑", "值得一提的是", "综上所述", "不难发现", "在当今时代", "在当今社会", "总而言之", "不可否认的是"}

func (s Story) Check(policy, personal []string) Report {
	lines := s.Lines()
	r := Report{Blocks: []string{}, Warnings: []string{}, Paragraphs: len(lines), Characters: utf8.RuneCountInString(strings.Join(lines, ""))}
	all := s.Topic + "\n" + s.Title + "\n" + s.Summary + "\n" + s.Body + "\n" + strings.Join(s.Tags, " ")
	for _, v := range s.Images {
		all += "\n" + v.Alt
		if v.After > len(lines) {
			r.Blocks = append(r.Blocks, "配图位置超过正文段落数")
		}
	}
	if !Multiline(all, 15000) || secret.MatchString(norm.NFKC.String(all)) {
		r.Blocks = append(r.Blocks, "移除疑似凭据或异常控制字符后再提交")
	}
	k := Key(all)
	for i, words := range [][]string{policy, personal} {
		for _, w := range words {
			if strings.Contains(k, Key(w)) {
				if i == 0 {
					r.Blocks = append(r.Blocks, "命中组织禁用词，请联系内容管理员核对")
				} else {
					r.Blocks = append(r.Blocks, "命中个人避用词「"+w+"」")
				}
				break
			}
		}
	}
	if r.Characters < 24 {
		r.Blocks = append(r.Blocks, "正文至少需要 24 字")
	}
	if s.Layout == "cards" {
		if len(lines) < 2 || len(lines) > 8 {
			r.Blocks = append(r.Blocks, "竖版笔记需 2–8 个正文段落，每段一张卡片，另有封面")
		}
		if utf8.RuneCountInString(s.Title) > 36 || utf8.RuneCountInString(s.Summary) > 88 {
			r.Blocks = append(r.Blocks, "卡片标题最多 36 字，摘要最多 88 字")
		}
		for i, l := range lines {
			if utf8.RuneCountInString(l) > 120 {
				r.Blocks = append(r.Blocks, fmt.Sprintf("第 %d 段超过 120 字，请拆分卡片", i+1))
			}
		}
	}
	seen := map[string]bool{}
	for _, l := range lines {
		key := Key(l)
		if key != "" && seen[key] {
			r.Repeated++
		}
		seen[key] = true
		if utf8.RuneCountInString(l) > 220 {
			r.LongLines++
		}
		for _, w := range fillers {
			r.Fillers += strings.Count(l, w)
		}
	}
	if r.Fillers > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("有 %d 处套话，建议改成具体事实", r.Fillers))
	}
	if r.Repeated > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("有 %d 段文字重复", r.Repeated))
	}
	if r.LongLines > 0 {
		r.Warnings = append(r.Warnings, "部分段落超过 220 字，建议拆段")
	}
	if len(s.Sources) == 0 {
		r.Warnings = append(r.Warnings, "没有引用内部资料，请人工核对事实和数字")
	}
	r.score(s)
	return r
}
