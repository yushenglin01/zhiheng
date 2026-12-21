package wiki

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/localindex"
	"zhiheng/internal/store"
)

// Page types remain private until their owner explicitly shares a page.
type Template struct {
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	Prompt   string `json:"prompt"`
	Category string `json:"category"`
}
type Dictionary struct {
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
}
type Recipe struct {
	Templates []Template   `json:"templates"`
	Entities  []Dictionary `json:"entities"`
	Auto      bool         `json:"auto"`
	Daily     bool         `json:"daily"`
	Hour      int          `json:"hour"`
	AgentID   int64        `json:"agentId"`
	SkillID   int64        `json:"skillId"`
}

func (r Recipe) Validate(categories []string) error {
	if len(r.Templates) < 1 || len(r.Templates) > 6 || len(r.Entities) > 100 || r.Hour < 0 || r.Hour > 23 || r.AgentID < 0 || r.SkillID < 0 || (r.AgentID == 0) != (r.SkillID == 0) {
		return core.Bad("请检查模板、员工或调度时间，最多 6 类页面和 100 个实体")
	}
	seen := map[string]bool{}
	for _, t := range r.Templates {
		key := normalize(t.Name)
		if !core.Text(t.Name, 44) || seen[key] || strings.ContainsAny(t.Name, "[]") || !core.Text(t.Prompt, 220) || !slices.Contains(categories, t.Category) || (t.Scope != "document" && t.Scope != "collection") {
			return core.Bad("页面类型不可重复，请检查名称、分类、加工范围与提取要求")
		}
		seen[key] = true
	}
	seen = map[string]bool{}
	for _, e := range r.Entities {
		if !core.Text(e.Kind, 32) || len(e.Aliases) > 15 {
			return core.Bad("请填写实体类型，别名最多 15 个")
		}
		for _, name := range append([]string{e.Name}, e.Aliases...) {
			n := normalize(name)
			if !core.Text(name, 50) || seen[n] || strings.ContainsAny(n, "[]") {
				return core.Bad("同一名称或别名只能归属一个实体")
			}
			seen[n] = true
		}
	}
	return nil
}

type Entity struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Mentions []string `json:"mentions"`
}
type Chunk struct {
	ID         int      `json:"id"`
	DocumentID int64    `json:"documentId"`
	Revision   int64    `json:"revision"`
	Paragraph  int      `json:"paragraph"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	Hash       string   `json:"hash,omitempty"`
	Entities   []Entity `json:"entities"`
}
type Snapshot struct {
	Chunks []Chunk `json:"chunks"`
	Graph  Index   `json:"graph"`
	Reused int     `json:"reused"`
}
type alias struct {
	value string
	key   string
	entry Entity
}

func dictionary(entries []Dictionary) (*regexp.Regexp, map[string]alias) {
	keys := []string{}
	records := map[string]alias{}
	for _, d := range entries {
		for _, s := range append([]string{d.Name}, d.Aliases...) {
			v := normalize(s)
			keys = append(keys, regexp.QuoteMeta(v))
			records[v] = alias{s, normalize(d.Name), Entity{Kind: d.Kind, Name: d.Name}}
		}
	}
	if len(keys) == 0 {
		return nil, records
	}
	sort.SliceStable(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	re, e := regexp.Compile(strings.Join(keys, "|"))
	if e != nil {
		return nil, records
	}
	return re, records
}
func extract(text string, re *regexp.Regexp, records map[string]alias) []Entity {
	out := []Entity{}
	pos := map[string]int{}
	addEntity := func(hit string) {
		v, ok := records[normalize(hit)]
		if !ok {
			v = alias{hit, normalize(hit), Entity{Kind: "术语", Name: hit}}
		}
		i, ok := pos[v.key]
		if !ok {
			if len(out) >= 64 {
				return
			}
			i = len(out)
			pos[v.key] = i
			out = append(out, v.entry)
		}
		out[i].Mentions = unique(out[i].Mentions, v.value)
	}
	if re != nil {
		for _, v := range re.FindAllString(strings.ToLower(text), -1) {
			addEntity(v)
		}
	}
	for _, v := range terms.FindAllStringSubmatch(text, 64) {
		addEntity(strings.Join(v[1:], ""))
	}
	return out
}
func Compile(docs []store.Document, focus string, rules []Dictionary, prior []Chunk) (Snapshot, error) {
	reuse := map[string][]Entity{}
	for _, p := range prior {
		reuse[p.Hash] = p.Entities
	}
	re, records := dictionary(rules)
	if len(records) > 0 && re == nil {
		return Snapshot{}, core.Bad("实体词典过大")
	}
	dictionaryHash := sha256.Sum256([]byte(core.JSON(rules)))
	s := Snapshot{Graph: buildWithAliases(docs, focus, nil, records)}
	for i, d := range docs {
		for _, p := range localindex.Split([]string{d.Body}) {
			if len(s.Chunks) >= 2400 {
				return Snapshot{}, core.Bad("分块数量超过 2400，请拆分资料")
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(append(dictionaryHash[:], p.Body...)))
			entities, ok := reuse[hash]
			if ok {
				s.Reused++
			} else {
				entities = extract(p.Body, re, records)
			}
			s.Chunks = append(s.Chunks, Chunk{len(s.Chunks) + 1, d.ID, d.Revision, p.Paragraph, d.Title, p.Body, hash, entities})
			for _, v := range entities {
				s.addEntity(v, i+1, d.ID, p.Body)
			}
		}
	}
	return s, nil
}
func (s *Snapshot) addEntity(v Entity, n int, doc int64, body string) {
	key := "term/" + normalize(v.Name)
	from := "doc/" + fmt.Sprint(doc)
	i := slices.IndexFunc(s.Graph.Pages, func(p Page) bool { return p.Key == key })
	if i < 0 {
		if len(s.Graph.Pages) >= 240 {
			s.Graph.Clipped = true
			return
		}
		i = len(s.Graph.Pages)
		s.Graph.Pages = append(s.Graph.Pages, Page{Key: key, Kind: "entity", Title: v.Name})
	}
	if slices.Contains(s.Graph.Pages[i].Incoming, from) {
		return
	}
	if len(s.Graph.Edges) >= 1000 {
		s.Graph.Clipped = true
		return
	}
	add(&s.Graph.Pages[i], n, body)
	s.Graph.Pages[i].Incoming = append(s.Graph.Pages[i].Incoming, from)
	for j, p := range s.Graph.Pages {
		if p.Key == from {
			s.Graph.Pages[j].Links = unique(p.Links, key)
			break
		}
	}
	s.Graph.Edges = append(s.Graph.Edges, Edge{from, key, "提及 · " + v.Kind, n})
}

func (s Snapshot) Search(q string, limit int, expand bool) []Chunk {
	type rank struct {
		n     int
		score float64
	}
	list := []rank{}
	query := localindex.Parse(q, nil)
	for i, c := range s.Chunks {
		value, _ := query.Score(c.Title, c.Body, localindex.Embed(c.Body), 0)
		if strings.Contains(normalize(c.Body+" "+c.Title), normalize(q)) {
			value += 3
		}
		for _, e := range c.Entities {
			if strings.Contains(normalize(q), normalize(e.Name)) {
				value += 2
			}
		}
		if value > 0 {
			list = append(list, rank{i, value})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	found := []Chunk{}
	seen := map[int]bool{}
	terms := map[string]bool{}
	push := func(c Chunk) {
		if len(found) < limit && !seen[c.ID] {
			seen[c.ID] = true
			found = append(found, c)
		}
	}
	for _, r := range list[:min(len(list), limit)] {
		c := s.Chunks[r.n]
		push(c)
		for _, v := range c.Entities {
			terms[v.Name] = true
		}
		if expand && len(found) >= max(1, limit/2) {
			break
		}
	}
	if expand && len(terms) > 0 {
		for _, c := range s.Chunks {
			if slices.ContainsFunc(c.Entities, func(e Entity) bool { return terms[e.Name] }) {
				push(c)
			}
		}
	}
	for _, r := range list {
		push(s.Chunks[r.n])
	}
	return found
}
func (s Snapshot) Neighbors(key string, hops int) ([]Edge, error) {
	if hops < 1 || hops > 3 {
		return nil, core.Bad("只允许 1 到 3 跳")
	}
	if _, ok := s.Graph.Find(key); !ok {
		return nil, core.Missing
	}
	reach := map[string]bool{key: true}
	seen := map[int]bool{}
	results := []Edge{}
	for range hops {
		next := map[string]bool{}
		for i, e := range s.Graph.Edges {
			if !seen[i] && (reach[e.From] || reach[e.To]) {
				seen[i] = true
				results = append(results, e)
				next[e.From] = true
				next[e.To] = true
			}
		}
		reach = next
	}
	return results, nil
}

type Source struct {
	Chunk int    `json:"chunk"`
	Quote string `json:"quote"`
}
type Draft struct {
	Type     string   `json:"type"`
	Body     string   `json:"body"`
	Evidence []Source `json:"evidence"`
}

func (d Draft) Valid(selected []Chunk, types []Template) bool {
	if !slices.ContainsFunc(types, func(t Template) bool { return t.Name == d.Type }) || strings.TrimSpace(d.Body) == "" || len([]rune(d.Body)) > 5800 || strings.ContainsRune(d.Body, 0) || len(d.Evidence) == 0 || len(d.Evidence) > 16 {
		return false
	}
	for _, e := range d.Evidence {
		if !core.Text(e.Quote, 430) || !slices.ContainsFunc(selected, func(c Chunk) bool { return c.ID == e.Chunk && strings.Contains(c.Body, e.Quote) }) {
			return false
		}
	}
	return true
}
func Extractive(parts []Chunk, t Template) Draft {
	d := Draft{Type: t.Name}
	ids := map[int64]bool{}
	for _, p := range parts {
		if ids[p.DocumentID] || len(d.Evidence) >= 12 {
			continue
		}
		ids[p.DocumentID] = true
		quote := agent.Passage(p.Body, t.Prompt)
		if !strings.Contains(p.Body, quote) || len([]rune(quote)) > 300 || strings.TrimSpace(quote) == "" {
			quote = string([]rune(p.Body)[:min(len([]rune(p.Body)), 300)])
		}
		quote = strings.TrimSpace(strings.Split(quote, "\n")[0])
		if quote == "" {
			continue
		}
		d.Body += fmt.Sprintf("【%s】%s [#%d]\n", p.Title, quote, p.ID)
		d.Evidence = append(d.Evidence, Source{p.ID, quote})
	}
	return d
}
func Links(text string) []string {
	out := []string{}
	for _, m := range wikilink.FindAllStringSubmatch(text, -1) {
		out = unique(out, strings.TrimSpace(m[1]))
	}
	return out
}
func Repair(text string, changes map[string]string) string {
	return wikilink.ReplaceAllStringFunc(text, func(s string) string {
		if dest, ok := changes[strings.TrimSpace(s[2:len(s)-2])]; ok {
			return "[[" + dest + "]]"
		}
		return s
	})
}
