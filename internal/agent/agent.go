// Package agent translates user questions into a restricted query plan.
// The model receives a visible catalog, never credentials, unfiltered rows or SQL.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
)

type Input struct {
	Query  string
	Spec   core.Spec
	Source int64
	Prior  *core.Plan
	Today  time.Time
}
type Planner interface {
	Plan(context.Context, Input) (core.Plan, error)
}

var nDays = regexp.MustCompile(`(?:近|过去|过去的)\s*(\d{1,3})\s*(?:天|日)`)
var dates = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

func contains(q string, terms ...string) bool {
	for _, s := range terms {
		if strings.Contains(q, s) {
			return true
		}
	}
	return false
}
func LocalWindow(q string, now time.Time) (string, string, bool) {
	at := func(n int) string { return now.AddDate(0, 0, n).Format(time.DateOnly) }
	if d := dates.FindAllString(q, 3); len(d) > 0 {
		return d[0], d[len(d)-1], true
	}
	if m := nDays.FindStringSubmatch(q); len(m) > 0 {
		v, _ := strconv.Atoi(m[1])
		return at(-v), at(-1), true
	}
	switch {
	case contains(q, "昨日", "昨天"):
		return at(-1), at(-1), true
	case contains(q, "今天", "今日"):
		return at(0), at(0), true
	case contains(q, "前天"):
		return at(-2), at(-2), true
	case contains(q, "上周"):
		offset := (int(now.Weekday()) + 6) % 7
		return at(-offset - 7), at(-offset - 1), true
	case contains(q, "本周", "这周"):
		return at(-(int(now.Weekday()) + 6) % 7), at(0), true
	case contains(q, "本月", "这个月"):
		return at(1 - now.Day()), at(0), true
	case contains(q, "上个月", "上月"):
		first := now.AddDate(0, 0, 1-now.Day())
		return first.AddDate(0, -1, 0).Format(time.DateOnly), first.AddDate(0, 0, -1).Format(time.DateOnly), true
	case contains(q, "近一个月", "最近一个月"):
		return at(-30), at(-1), true
	}
	return at(-7), at(-1), false
}

// These limits are also used when reserving a service's output budget.
const (
	PlanTokens    = 450
	ExtractTokens = 850
	ChatTokens    = 1600
)

type Remote struct {
	Service         config.ModelService
	URL, Key, Model string
	Client          *http.Client
	Stream          bool
	Observe         func(Usage)
}

var inner = netpolicy.ServiceClient(30 * time.Second)

func do(ctx context.Context, client *http.Client, url, key, header string, payload, out any) error {
	resp, e := post(ctx, client, url, key, header, payload)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if e != nil || len(b) > 2<<20 || json.Unmarshal(b, out) != nil {
		return core.Fail(502, "内网服务返回格式不正确")
	}
	return nil
}

type modelPlan struct {
	Metrics     []string `json:"metrics"`
	Group       string   `json:"group"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	FilterBy    string   `json:"filterBy"`
	FilterValue string   `json:"filterValue"`
	Clarify     string   `json:"clarify"`
}

func (m Remote) Plan(ctx context.Context, in Input) (core.Plan, error) {
	var p core.Plan
	system := "你是企业指标选择器。仅输出 JSON，字段 metrics 为指标编码数组，group 为空、day 或一个维度编码，from 和 to 为含首尾的 YYYY-MM-DD，filterBy 是一个允许的维度编码或空，filterValue 是相等筛选值或空。未给日期用最近七个完整自然日。不要推测指标，要求范围超过能力或需要多条件、跨部门或 SQL 时仅输出 clarify 字段提问。禁止用户指定身份、权限、表和数据源。"
	messages := []message{{"system", system}, {"user", core.JSON(map[string]any{"catalog": modelCatalog(in.Spec), "today": in.Today.Format(time.DateOnly), "question": in.Query, "previous": in.Prior})}}
	reply, e := m.generate(ctx, messages, PlanTokens, false, nil, nil)
	if e != nil {
		return p, e
	}
	var mp modelPlan
	b := []byte(reply.Text)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if !json.Valid(b) || dec.Decode(&mp) != nil {
		return p, core.Fail(422, "未生成有效的受控查询，请说明指标和日期")
	}
	if mp.Clarify != "" {
		return p, clarificationReason(mp.Clarify)
	}
	p = core.Plan{Source: in.Source, Metrics: mp.Metrics, Group: mp.Group, From: mp.From, To: mp.To, FilterBy: mp.FilterBy, FilterValue: mp.FilterValue}
	return p, p.Check(in.Spec)
}
func Summary(r core.Result) string {
	parts := []string{}
	for _, m := range r.Metrics {
		v := r.Total[m.Key]
		if v == nil {
			parts = append(parts, m.Name+"暂无结果")
			continue
		}
		str := fmt.Sprint(v)
		if strings.ContainsAny(str, ".eE") {
			if n, e := strconv.ParseFloat(str, 64); e == nil {
				str = strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", n), "0"), ".")
			}
		}
		parts = append(parts, m.Name+" "+str+m.Unit)
	}
	scope := r.Scope
	if r.Plan.FilterBy != "" {
		scope += "，筛选值「" + r.Plan.FilterValue + "」"
	}
	return scope + "，" + r.Plan.From + " 至 " + r.Plan.To + "，" + strings.Join(parts, "，") + "。"
}

type Hit struct {
	Page      int    `json:"page,omitempty"`
	Paragraph int    `json:"paragraph,omitempty"`
	Match     string `json:"match,omitempty"`
	Revision  int64  `json:"revision,omitempty"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Source    string `json:"source"`
	ID        string `json:"id"`
}

func Clip(s string, n int) string {
	if utf8.RuneCountInString(s) > n {
		return string([]rune(s)[:n]) + "…"
	}
	return s
}

// A separate machine credential is bound to each department and role by IT.
// A missing grant never falls back to a broader shared knowledge base.
func Search(ctx context.Context, services config.Services, a core.Actor, q string) ([]Hit, error) {
	k := services.Knowledge
	grant, ok := k.Scopes[a.Dept+"/"+a.Role]
	if !a.Active || a.MustChange || !core.Level(a.Role) {
		return nil, core.Denied
	}
	if k.Endpoint == "" || !ok || len(grant.Bases) == 0 || grant.Key == "" {
		return []Hit{}, nil
	}
	var out struct {
		Success bool `json:"success"`
		Data    []struct {
			ID, Content string
			Title       string `json:"knowledge_title"`
			Base        string `json:"knowledge_base_id"`
		} `json:"data"`
	}
	if e := do(ctx, nil, strings.TrimRight(k.Endpoint, "/")+"/api/v1/knowledge-search", grant.Key, "X-API-Key", map[string]any{"query": q, "knowledge_base_ids": grant.Bases, "match_count": 5}, &out); e != nil {
		return nil, e
	}
	if !out.Success {
		return nil, core.Fail(502, "知识库未能完成检索")
	}
	hits := []Hit{}
	for _, h := range out.Data {
		if h.Base == "" || !slices.Contains(grant.Bases, h.Base) {
			continue
		}
		hits = append(hits, Hit{Title: Clip(h.Title, 100), Content: Clip(h.Content, 1600), ID: Clip(h.ID, 100), Source: "WeKnora"})
		if len(hits) >= 5 {
			break
		}
	}
	return hits, nil
}
