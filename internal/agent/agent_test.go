package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func input(q string) Input {
	return Input{
		Query: q, Today: time.Date(2026, 1, 1, 12, 1, 1, 0, config.Shanghai), Source: 3,
		Spec: core.Spec{Date: "c0", Dept: "c1", Dimensions: []core.Dimension{{Key: "c2", Name: "渠道", Level: "member"}, {Key: "c3", Name: "游戏", Level: "member"}},
			Metrics: []core.Metric{{Key: "cost", Name: "投放消耗", Field: "c4", Level: "member", Unit: "元"}, {Key: "revenue", Name: "充值收入", Field: "c5", Level: "member"}, {Key: "roi", Name: "投放 ROI", Field: "c5", Denom: "c4", Level: "member", Unit: "%"}}}}
}
func fixture() Local {
	return Local{Values: func(ctx context.Context, p core.Plan) ([]string, error) {
		if p.Group == "c2" {
			return []string{"巨量引擎", "腾讯广告", "歧义值"}, nil
		}
		return []string{"云端远征", "歧义值"}, nil
	}}
}
func TestLocalCalendar(t *testing.T) {
	for _, v := range []struct{ q, a, b string }{{"近7天", "2025-12-25", "2025-12-31"}, {"昨天", "2025-12-31", "2025-12-31"}, {"上周", "2025-12-22", "2025-12-28"}, {"本周", "2025-12-29", "2026-01-01"}, {"上月", "2025-12-01", "2025-12-31"}, {"本月", "2026-01-01", "2026-01-01"}, {"今天", "2026-01-01", "2026-01-01"}, {"2025-12-05 至 2025-12-20", "2025-12-05", "2025-12-20"}} {
		from, to, yes := LocalWindow(v.q, input("").Today)
		if !yes || from != v.a || to != v.b {
			t.Error(v.q, from, to)
		}
	}
}
func TestLocalQuestion(t *testing.T) {
	for _, v := range []struct{ q, metrics, group, col, value string }{
		{"近 7 天各渠道的投放消耗是多少？", "cost", "c2", "", ""},
		{"最近14天充值收入与投放ROI趋势", "revenue,roi", "day", "", ""},
		{"昨天巨量引擎的投放消耗", "cost", "", "c2", "巨量引擎"},
		{"昨天腾讯广告按游戏查看充值收入", "revenue", "c3", "c2", "腾讯广告"},
		{"渠道=巨量引擎 近7天投放消耗", "cost", "", "c2", "巨量引擎"},
		{"游戏为「Game X」 昨天投放 ROI 和充值收入", "revenue,roi", "", "c3", "Game X"},
		{"上周云端远征的投放消耗趋势", "cost", "day", "c3", "云端远征"},
		{"2025-12-01到2025-12-12按渠道查看充值收入", "revenue", "c2", "", ""},
		{"近七天按渠道查看投放消耗", "cost", "c2", "", ""},
	} {
		p, e := fixture().Plan(t.Context(), input(v.q))
		if e != nil || strings.Join(p.Metrics, ",") != v.metrics || p.Group != v.group || p.FilterBy != v.col || p.FilterValue != v.value {
			t.Errorf("%s => %+v %v", v.q, p, e)
		}
	}
}
func TestNoSilentBroadening(t *testing.T) {
	for _, q := range []string{"收入", "预测下周投放消耗", "按渠道和游戏看投放消耗", "明天投放消耗", "昨天和上周投放消耗", "昨天某不存在渠道投放消耗", "无权部门的投放消耗", "投放消耗和保密指标", "过去0天投放消耗", "近500天投放消耗", "歧义值的投放消耗", "仅看投放消耗", "渠道=A 游戏=B 充值收入", "巨量引擎和腾讯广告投放消耗", "按渠道每天充值收入", "上周和本周的充值收入", "投放消耗大于1", "2025-02-29投放消耗"} {
		if p, e := fixture().Plan(t.Context(), input(q)); e == nil {
			t.Errorf("unexpected plan for %s %+v", q, p)
		}
	}
}
func TestFollowup(t *testing.T) {
	l := fixture()
	p, e := l.Plan(t.Context(), input("昨日腾讯广告投放消耗和充值收入"))
	if e != nil {
		t.Fatal(e)
	}
	follow := input("按游戏呢")
	follow.Prior = &p
	x, e := l.Plan(t.Context(), follow)
	if e != nil || x.Group != "c3" || x.From != p.From || x.FilterValue != "腾讯广告" || !slices.Equal(x.Metrics, p.Metrics) {
		t.Fatal(x, e)
	}
	follow.Query = "取消筛选"
	y, e := l.Plan(t.Context(), follow)
	if e != nil || y.FilterBy != "" || y.FilterValue != "" {
		t.Fatal(y, e)
	}
	follow.Prior.Source = 80
	if _, e = l.Plan(t.Context(), follow); e == nil {
		t.Fatal("cross-source context reused")
	}
}

func TestPrivateModel(t *testing.T) {
	for _, tc := range []struct {
		status   int
		content  string
		expected int
	}{
		{200, `{"metrics":["cost"],"group":"day","from":"2025-01-01","to":"2025-01-02"}`, 0},
		{200, `{"metrics":["hidden"],"from":"2025-01-01","to":"2025-01-01"}`, 403},
		{200, `{"metrics":["cost"],"group":"hidden","from":"2025-01-01","to":"2025-01-01"}`, 403},
		{200, `{"metrics":["cost"],"sql":"not a plan"}`, 422},
		{200, `{"metrics":["cost"],"sourceId":3}`, 422},
		{200, `{"clarify":"need scope"}`, 400},
		{200, "invalid", 422}, {429, "", 429}, {401, "", 502}, {500, "", 502},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-secret" {
				t.Error("invalid contract")
			}
			b, _ := io.ReadAll(r.Body)
			for _, k := range []string{"test-secret", "deptField", "dateField", "denominator", "c4", "level"} {
				if strings.Contains(string(b), k) {
					t.Error("unexpected model field", k)
				}
			}
			w.WriteHeader(tc.status)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": tc.content}}}})
		}))
		m := Remote{URL: srv.URL + "/v1", Model: "internal", Key: "test-secret"}
		p, e := m.Plan(t.Context(), input("昨天的投放消耗"))
		srv.Close()
		if tc.expected == 0 {
			if e != nil || p.Source != 3 || p.Group != "day" || p.Metrics[0] != "cost" {
				t.Fatal(p, e)
			}
		} else if code, reason := core.Public(e); code != tc.expected || strings.Contains(reason, "test-secret") {
			t.Fatal(code, e)
		}
	}
}
func TestKnowledgeGrant(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/knowledge-search" || r.Header.Get("X-API-Key") != "fixture-only" {
			t.Error("unexpected request")
		}
		var input struct {
			Bases []string `json:"knowledge_base_ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&input)
		if !slices.Equal(input.Bases, []string{"kb-a"}) {
			t.Error("grant changed")
		}
		fmt.Fprint(w, `{"success":true,"data":[{"id":"one","knowledge_base_id":"kb-a","knowledge_title":"allowed","content":"ok"},{"id":"two","knowledge_base_id":"kb-b","content":"out of scope"},{"id":"three","content":"no proof"}]}`)
	}))
	defer server.Close()
	var cfg config.Services
	if e := json.Unmarshal([]byte(fmt.Sprintf(`{"knowledge":{"endpoint":%q,"scopes":{"市场/member":{"key":"fixture-only","bases":["kb-a"]}}}}`, server.URL)), &cfg); e != nil {
		t.Fatal(e)
	}
	a := core.Actor{Active: true, Dept: "市场", Role: "member"}
	hits, e := Search(t.Context(), cfg, a, "query")
	if e != nil || len(hits) != 1 || hits[0].ID != "one" || hits[0].Content != "ok" {
		t.Fatal(hits, e)
	}
	a.Dept = "财务"
	hits, e = Search(t.Context(), cfg, a, "query")
	if e != nil || len(hits) > 0 {
		t.Fatal(hits, e)
	}
	a.Active = false
	if _, e = Search(t.Context(), cfg, a, "query"); e == nil {
		t.Fatal("inactive")
	}
}
