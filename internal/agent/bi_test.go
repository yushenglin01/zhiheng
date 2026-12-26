package agent

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"zhiheng/internal/core"
	"zhiheng/internal/data"
)

type biChat struct {
	input  ChatInput
	answer string
	calls  int
}

func (f *biChat) Chat(_ context.Context, in ChatInput) (ChatOutput, error) {
	f.input = in
	f.calls++
	return ChatOutput{Text: f.answer}, nil
}

func reportSpec() core.Spec {
	return core.Spec{
		Date: "c0", Dept: "c1", Business: &core.Business{Topic: "游戏投放", Grain: "渠道与游戏", Calendar: "按支付日", UniqueBy: []string{"c0", "c3"}},
		Dimensions: []core.Dimension{{Key: "c2", Name: "投放媒体", Aliases: "渠道,推广渠道", Level: "member"}, {Key: "c3", Name: "游戏", Level: "member"}},
		Metrics: []core.Metric{
			{Key: "paid", Name: "成功流水", Aliases: "收入,充值", Unit: "元", Level: "member", Field: "c4", Agg: "sum", WhereField: "c7", WhereValue: "paid"},
			{Key: "net", Name: "退款后净收入", Aliases: "收入,净额", Unit: "元", Level: "admin", Agg: "difference", Field: "c4", Denom: "c5"},
			{Key: "roi", Name: "投放回报率", Aliases: "投放 ROI,ROAS", Unit: "%", Level: "member", Agg: "ratio", Field: "c4", Denom: "c6"},
		},
	}
}
func TestResolveDictionary(t *testing.T) {
	s := reportSpec()
	ask := func(question string, answers map[string]string) Terms {
		t.Helper()
		out, e := ResolveTerms(question, s, answers)
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	choice := ask("按渠道查询收入", nil)
	if choice.Clarify == nil || choice.Clarify.Term != "收入" || len(choice.Clarify.Options) != 2 || strings.Contains(core.JSON(choice.Clarify), "c4") {
		t.Fatal(choice)
	}
	resolved := ask("按渠道查询收入", map[string]string{"收入": "net"})
	if resolved.Question != "按投放媒体查询退款后净收入" || !slices.Equal(resolved.Metrics, []string{"net"}) || !slices.Equal(resolved.Dimensions, []string{"c2"}) {
		t.Fatal(resolved)
	}
	if resolved.Check([]string{"paid"}) == nil {
		t.Fatal("dropped confirmed metric")
	}
	if out := ask("看退款后净收入", nil); out.Clarify != nil || !slices.Equal(out.Metrics, []string{"net"}) {
		t.Fatal(out)
	}
	for _, ans := range []map[string]string{{"收入": "roi"}, {"其他": "net"}} {
		if _, err := ResolveTerms("收入", s, ans); err == nil {
			t.Fatal("foreign answer accepted", ans)
		}
	}
	limited := s.For(core.Actor{Role: "member", Active: true})
	out, err := ResolveTerms("按渠道看收入", limited, nil)
	if err != nil || out.Clarify != nil || out.Question != "按投放媒体看成功流水" {
		t.Fatal(out, err)
	}
	if _, err = ResolveTerms("收入", limited, map[string]string{"收入": "net"}); err == nil {
		t.Fatal("hidden option accepted")
	}
	for _, word := range []string{"投放ROI", "投放 ROI", "投放  roi", "roas"} {
		if out := ask("按渠道看"+word, nil); !slices.Equal(out.Metrics, []string{"roi"}) {
			t.Errorf("failed term %s: %+v", word, out)
		}
	}
	if out := ask("看xroas_id", nil); len(out.Metrics) != 0 {
		t.Fatal("partial code", out)
	}
	for _, value := range []string{"收入", "“收入 Media”", "「ROAS 的渠道」"} {
		q := "渠道=" + value + " 查询净额"
		out := ask(q, nil)
		if out.Clarify != nil || out.Question != "投放媒体="+value+" 查询退款后净收入" || !slices.Equal(out.Metrics, []string{"net"}) {
			t.Errorf("literal changed: %+v", out)
		}
	}
}

func TestUnderstandSnapshotContract(t *testing.T) {
	snap, e := data.Parse([]byte("stat_day,dept,district,amount_fen,pay_status\n20261225,私密部门,绝密地区,784321,paid\n20261225,私密部门,绝密地区,11111,failed\n"))
	if e != nil {
		t.Fatal(e)
	}
	const valid = `{"topic":"收款","grain":"每行一笔付款","calendar":"支付日","dateField":"c0","deptField":"c1","uniqueBy":["c0"],"dimensions":[{"key":"c2","name":"大区","aliases":"区域"}],"metrics":[{"key":"cash","name":"成功流水","agg":"sum","field":"c3","unit":"元","divisor":100,"whereField":"c4","whereValue":"paid","aliases":"收入"}]}`
	f := &biChat{answer: valid}
	prev := core.Spec{Audience: "selected", Departments: []string{"私密部门"}, Dept: "c1"}
	result, e := Understand(context.Background(), f, snap, "回款分析", "计算成功收款", prev, []data.CatalogEntry{{Name: "amount_fen", Type: "integer", Comment: "单位分"}})
	if e != nil {
		t.Fatal(e)
	}
	if !strings.HasPrefix(f.input.Instruction, biProtocol) || !f.input.Extended || !strings.Contains(f.input.Message, "单位分") || len(f.input.Files) > 0 || len(f.input.History) > 0 {
		t.Fatal("unexpected prompt")
	}
	for _, raw := range []string{"私密部门", "绝密地区", "784321", "11111", "sample", "csv"} {
		if strings.Contains(f.input.Message, raw) {
			t.Fatal("raw value in prompt", raw)
		}
	}
	spec := result.Spec
	if spec.Audience != "selected" || !slices.Equal(spec.Departments, prev.Departments) || spec.Metrics[0].Level != "admin" || spec.Dimensions[0].Level != "admin" || spec.Metrics[0].Divisor != 100 || len(spec.Business.UniqueBy) != 0 || len(result.Warnings) == 0 {
		t.Fatal(result)
	}
	for _, pair := range [][2]string{
		{`"topic"`, `"sql":"select x","topic"`},
		{`"name":"成功流水"`, `"level":"member","name":"成功流水"`},
		{`"whereValue":"paid"`, `"whereValue":"unverified"`},
		{`"dateField":"c0"`, `"dateField":"c3"`},
		{`"field":"c3"`, `"field":"c13"`},
		{`"divisor":100`, `"divisor":20`},
	} {
		f.answer = strings.Replace(valid, pair[0], pair[1], 1)
		if _, e = Understand(context.Background(), f, snap, "合成订单", "", prev, nil); e == nil {
			t.Fatalf("accepted %q", pair)
		}
	}
}

func TestReportDesignFromAuthorizedTerms(t *testing.T) {
	s := reportSpec()
	f := &biChat{}
	const q = "2026-12-19 至 2026-12-25 的收入，按渠道和游戏，附每日趋势和环比"
	terms, e := ResolveTerms(q, s, map[string]string{"收入": "net"})
	if e != nil {
		t.Fatal(e)
	}
	design := func(terms Terms, answer string) (ReportDesign, error) {
		f.answer = answer
		return DesignReport(context.Background(), f, Input{Source: 7, Spec: s, Today: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)}, terms, "2026-12-12", "2026-12-25")
	}
	const valid = `{"title":"收入周报","metrics":["net"],"groups":["c2","c3","day"],"from":"2026-12-19","to":"2026-12-25","compare":true}`
	out, e := design(terms, valid)
	if e != nil || out.Plan.Source != 7 || !out.Layout.Compare || !slices.Equal(out.Layout.More, []string{"c3", "day"}) {
		t.Fatal(out, e)
	}
	if !strings.Contains(f.input.Message, "按支付日") {
		t.Fatal("business context lost")
	}
	for _, bad := range []string{"whereValue", "c4", "c5", "c7", "uniqueBy", "deptField", "denominator", "level"} {
		if strings.Contains(f.input.Message, bad) {
			t.Fatalf("physical mapping %s leaked", bad)
		}
	}
	for _, pair := range [][2]string{
		{`"net"`, `"paid"`}, {`"net"`, `"net","made_up"`}, {`"c2"`, `"c7"`}, {`"day"`, `"c2"`},
		{`,"day"`, ""}, {`"c3",`, ""}, {"12-19", "12-13"}, {"true", "false"},
		{`"compare"`, `"targets":[1],"compare"`}, {`"compare"`, `"sql":"ignored","compare"`},
		{`"compare"`, `"filterBy":"c2","filterValue":"无关","compare"`},
	} {
		if _, e = design(terms, strings.Replace(valid, pair[0], pair[1], 1)); e == nil {
			t.Errorf("accepted %v", pair)
		}
	}
	if _, e = design(terms, "{} {}"); e == nil {
		t.Fatal("extra document accepted")
	}
	before := f.calls
	if _, e = design(Terms{Question: "按渠道看收入同比"}, valid); e == nil || before != f.calls {
		t.Fatal("unsupported request was sent")
	}
	terms, e = ResolveTerms("2026-12-19 至 2026-12-25 渠道=搜索广告 的净额", s, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = design(terms, strings.Replace(valid, `"compare":true`, `"filterBy":"c2","filterValue":"搜索"`, 1)); e == nil {
		t.Fatal("partial filter accepted")
	}
}
