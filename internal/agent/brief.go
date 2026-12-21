package agent

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Extract from the caller's already-authorized material. No inference or
// implicit search of other users' workspaces. All citation indexes are 1-based.
type Reading struct {
	Citation int    `json:"citation"`
	Quote    string `json:"quote"`
	Matched  bool   `json:"matched"`
}
type Topic struct {
	Name       string `json:"name"`
	References []int  `json:"references"`
}

var topics = regexp.MustCompile(`\[\[([^\[\]\r\n]{2,36})\]\]|【([^【】\r\n]{2,36})】|#([\p{Han}a-zA-Z0-9_-]{2,32})|\b([A-Z][A-Z0-9]{1,11})\b`)
var sentences = regexp.MustCompile(`[^。！？\r\n]+[。！？]?`)

func Readings(focus string, hits []Hit) ([]Reading, []Topic) {
	needle := strings.ToLower(strings.TrimSpace(Focus(focus)))
	selected := []Reading{}
	terms := []Topic{}
	indexed := map[string]int{}
	for i, h := range hits {
		var first, quote string
		for _, s := range sentences.FindAllString(h.Content, -1) {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if first == "" {
				first = s
			}
			if needle != "" && strings.Contains(strings.ToLower(s), needle) {
				quote = s
				break
			}
		}
		matched := quote != ""
		if !matched {
			quote = first
		}
		if utf8.RuneCountInString(quote) > 380 {
			off := strings.Index(strings.ToLower(quote), needle)
			start := 0
			if off > 0 {
				start = max(0, utf8.RuneCountInString(strings.ToLower(quote)[:off])-100)
			}
			runes := []rune(quote)
			start = min(start, len(runes)-380)
			quote = string(runes[start : start+380])
		}
		selected = append(selected, Reading{Citation: i + 1, Quote: quote, Matched: matched})
		for _, m := range topics.FindAllStringSubmatch(h.Title+"\n"+h.Content, 64) {
			name := strings.TrimSpace(strings.Join(m[1:], ""))
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			k, ok := indexed[key]
			if !ok {
				k = len(terms)
				indexed[key] = k
				terms = append(terms, Topic{Name: name})
			}
			if !slices.Contains(terms[k].References, i+1) {
				terms[k].References = append(terms[k].References, i+1)
			}
		}
	}
	shared := []Topic{}
	for _, v := range terms {
		if len(v.References) > 1 {
			shared = append(shared, v)
		}
	}
	slices.SortStableFunc(shared, func(a, b Topic) int { return len(b.References) - len(a.References) })
	return selected, shared[:min(24, len(shared))]
}

func BriefHit(id, revision int64, title, body, focus string) Hit {
	return Hit{ID: fmt.Sprint(id), Revision: revision, Title: title, Content: Passage(body, Focus(focus)), Source: "平台知识库"}
}
