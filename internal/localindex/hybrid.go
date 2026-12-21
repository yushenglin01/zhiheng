// Package localindex uses sparse, unit-scaled token vectors. Its only semantic
// expansion comes from the workspace glossary. No inference service is used.
package localindex

import (
	"hash/fnv"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

type Vector map[string]float64
type Passage struct {
	Page, Paragraph int
	Body            string
}

func Split(pages []string) []Passage {
	out := []Passage{}
	for no, text := range pages {
		var b []rune
		start := 1
		flush := func() {
			if s := strings.TrimSpace(string(b)); s != "" {
				out = append(out, Passage{no + 1, start, s})
			}
			b = nil
		}
		for i, line := range strings.Split(text, "\n") {
			part := []rune(line)
			if len(b) > 0 && len(b)+len(part) > 980 {
				flush()
			}
			if len(b) == 0 {
				start = i + 1
			} else {
				b = append(b, '\n')
			}
			for len(part) > 1080 {
				b = append(b, part[:1080]...)
				flush()
				part = part[960:]
				start = i + 1
			}
			b = append(b, part...)
		}
		flush()
	}
	return out
}
func hash(s string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return "w" + strconv.FormatUint(h.Sum64(), 36)
}

var words = regexp.MustCompile(`[\p{Han}]+|[a-z0-9]+(?:[\-_/\.][a-z0-9]+)*`)
var identifier = regexp.MustCompile(`[a-z][a-z0-9]{0,30}[-_/]\d[\da-z_/.-]*`)

func Embed(s string) Vector {
	v := Vector{}
	add := func(t string, weight float64) { k := hash(t); v[k] = min(4*weight, v[k]+weight) }
	for _, term := range words.FindAllString(strings.ToLower(s), -1) {
		chars := []rune(term)
		if !unicode.Is(unicode.Han, chars[0]) {
			add(term, 1.5)
			continue
		}
		if len(chars) == 1 {
			add(term, .25)
		}
		for i := 1; i < len(chars); i++ {
			add(string(chars[i-1:i+1]), 1)
		}
	}
	total := 0.0
	for _, x := range v {
		total += x * x
	}
	if total != 0 {
		n := math.Sqrt(total)
		for k, x := range v {
			v[k] = math.Round(x/n*1e6) / 1e6
		}
	}
	return v
}
func (v Vector) Terms() []string {
	out := make([]string, 0, len(v))
	for k := range v {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
func (v Vector) Similarity(candidate Vector) (float64, float64) {
	dot, covered := 0., 0.
	for k, x := range v {
		if y := candidate[k]; y > 0 {
			dot += x * y
			covered += x * x
		}
	}
	return dot, covered
}

type Variant struct {
	Text string
	V    Vector
}
type Query struct {
	Variants []Variant
	Required []string
}

func Parse(text string, groups [][]string) Query {
	s := strings.ToLower(strings.TrimSpace(text))
	q := Query{Required: identifier.FindAllString(s, -1)}
	seen := map[string]bool{}
	add := func(t string) {
		if len(q.Variants) < 12 && t != "" && !seen[t] {
			q.Variants = append(q.Variants, Variant{t, Embed(t)})
			seen[t] = true
		}
	}
	add(s)
	for _, g := range groups {
		for _, raw := range g {
			t := strings.ToLower(strings.TrimSpace(raw))
			if t == "" || !strings.Contains(s, t) {
				continue
			}
			for _, x := range g {
				add(strings.ReplaceAll(s, t, strings.ToLower(strings.TrimSpace(x))))
			}
		}
	}
	return q
}
func (q Query) TSQuery() string {
	keys := []string{}
	for _, v := range q.Variants {
		keys = append(keys, v.V.Terms()...)
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	return strings.Join(keys[:min(len(keys), 128)], " | ")
}
func (q Query) Score(title, body string, vector Vector, lexical float64) (float64, string) {
	title = strings.ToLower(title)
	body = strings.ToLower(body)
	for _, id := range q.Required {
		if !strings.Contains(body, id) && !strings.Contains(title, id) {
			return 0, ""
		}
	}
	best, mode := 0., ""
	for i, item := range q.Variants {
		sim, coverage := item.V.Similarity(vector)
		score := .62*sim + .33*min(coverage, 1) + .05*min(1, lexical)
		kind := "vector"
		hitTitle, hitText := strings.Contains(title, item.Text), strings.Contains(body, item.Text)
		if hitTitle || hitText {
			if i == 0 {
				score += 2
				kind = "exact"
			} else {
				score += 1
				kind = "synonym"
			}
			if hitText {
				score += .25
			}
		} else if len(q.Required) == 0 && (coverage < .52 || len(item.V) < 2) {
			continue
		}
		if score > best {
			best = score
			mode = kind
		}
	}
	return best, mode
}
