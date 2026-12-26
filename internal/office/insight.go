package office

import (
	"fmt"
	"strings"

	"zhiheng/internal/analytics"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

// Keep the amounts numeric, including negative contributions. All labels
// are inline strings, never spreadsheet formulas. Percentages are displayed
// in their original numeric scale (111 means 111 percent).
func insightSheet(title string, headers []string, rows [][]any) string {
	s := startSheet(len(headers)-1, true)
	s.line(36)
	s.text(0, title, 1)
	s.line(30)
	for col, h := range headers {
		s.text(col, h, 1)
	}
	for j, r := range rows {
		style := 2 * (j % 2)
		s.line(36)
		for col, v := range r {
			if n, ok := numeric(v); ok {
				fmt.Fprintf(s, `<c r="%c%d" s="%d" t="n"><v>%s</v></c>`, 'A'+col, s.row, style, n)
			} else if v != nil {
				s.text(col, fmt.Sprint(v), style)
			}
		}
	}
	return s.finish()
}
func InsightWorkbook(p analytics.Plan, sources []analytics.Source, i analytics.Insight) ([]byte, error) {
	if len(sources) == 0 || len(sources) != len(p.Sources) || len(i.Drivers) > 3 || i.Main.Key != i.Policy.Metric {
		return nil, core.Conflict
	}
	s := startSheet(1, false)
	s.note("知衡 · 经营分析", p.Title, 1)
	s.note("指标", strings.TrimSpace(i.Main.Name+" "+i.Main.Unit), 2)
	s.note("可见范围", i.Scope, 0)
	s.note("本期", i.From+" 至 "+i.To, 0)
	if i.PriorFrom != "" {
		s.note("前期", i.PriorFrom+" 至 "+i.PriorTo, 0)
	}
	if p.FilterBy != "" {
		s.note("筛选", p.FilterBy+" = "+p.FilterValue, 0)
	}
	s.note("检查结果", map[string]string{"alert": "实际预警", "watch": "预测预警", "insufficient": "数据不足", "normal": "正常"}[i.Status], 2)
	dir, unit := "下降", "%"
	if i.Policy.Direction == "up" {
		dir = "上升"
	}
	if i.Main.Unit == "%" {
		unit = "个百分点"
	}
	s.note("周期预警", fmt.Sprintf("%s至少 %g%s", dir, i.Policy.Limit, unit), 0)
	if i.Policy.Target != nil {
		s.note("日目标", fmt.Sprintf("%g%s", *i.Policy.Target, i.Main.Unit), 0)
	}
	if i.Policy.Outlier {
		s.note("单日异常", "与此前七日中位数比较，需达到设置的幅度，且超过三倍经校正的中位绝对偏差。", 0)
	}
	for _, n := range i.Signals {
		s.note("命中条件", n.Text, 2)
	}
	for _, n := range i.Notes {
		s.note("数据提示", n, 0)
	}
	if i.Outlook.Reason != "" {
		s.note("预测提示", i.Outlook.Reason, 0)
	}
	s.note("变化口径", "百分比指标的差额和变化幅度均为百分点。其余指标按差额除以前期绝对值计算变化百分比。空值不按零处理。", 0)
	s.note("归因口径", "各维度独立分解，不可跨维度相加。比率以两期平均权重和平均比率拆分，新增或退出的分组仅计入结构影响。只展示前八组及可加总的剩余贡献。", 0)
	s.note("预测口径", "各预测期独立滚动回测，选择平均绝对误差最小的方法。误差带按历史绝对误差第 90 百分位计算，不是置信区间。至少回测三次且整个区间越线才预警。", 0)
	for j, src := range sources {
		if src.Ref != p.Sources[j] {
			return nil, core.Conflict
		}
		kind := "业务表"
		if src.Lookup {
			kind = "快照维表"
		}
		s.note(fmt.Sprintf("%s %d", kind, j+1), fmt.Sprintf("%s · %s · v%d · %s 北京时间", src.Name, src.Kind, src.Version, src.AsOf.In(config.Shanghai).Format("2006-01-02 15:04")), 0)
	}
	for _, f := range i.Evidence {
		s.note("核算证据 · "+f.ID, f.Text, 0)
	}
	names := []string{"经营分析"}
	pages := []string{s.finish()}
	add := func(name string, header []string, rows [][]any) {
		names = append(names, name)
		pages = append(pages, insightSheet(name+" · "+i.Main.Name, header, rows))
	}
	var metrics [][]any
	for _, m := range i.Metrics {
		u := "%"
		if m.Unit == "%" {
			u = "百分点"
		}
		metrics = append(metrics, []any{m.Name, m.Unit, m.Previous, m.Current, m.Delta, m.Change, u})
	}
	add("指标对比", []string{"指标", "单位", "前期", "本期", "差额", "变化幅度", "变化幅度单位"}, metrics)
	for j, b := range i.Drivers {
		rows := [][]any{}
		for _, r := range b.Rows {
			presence := map[string]string{"new": "新增", "lost": "退出", "both": "两期均有", "rest": "其余合计"}[r.Presence]
			rows = append(rows, []any{r.Label, presence, r.Previous, r.Current, r.Delta, r.PreviousWeight, r.CurrentWeight, r.Mix, r.Within, r.Effect})
		}
		if b.Mode == "compare" {
			rows = append(rows, []any{"未分解", b.Reason})
		} else {
			rows = append(rows, []any{"合计", "", i.Main.Previous, i.Main.Current, i.Main.Delta, nil, nil, b.Mix, b.Within, i.Main.Delta})
		}
		if b.Fixed != nil {
			rows = append(rows, []any{"按前期占比重算", "保持各组本期表现", nil, b.Fixed})
		}
		add(analyticsTab(j+1, false, b.Name), []string{b.Name, "分组状态", "前期", "本期", "组内差额", "前期" + b.WeightName + "占比 %", "本期" + b.WeightName + "占比 %", "结构影响", "组内影响", "对整体变化的贡献"}, rows)
	}
	var days [][]any
	for _, h := range i.Outlook.History {
		days = append(days, []any{h.Day, h.Value})
	}
	for _, f := range i.Outlook.Future {
		risk := "未触发"
		if i.Policy.Target == nil {
			risk = "未设目标"
		} else if f.Tests < 3 {
			risk = "样本不足"
		} else if f.Risk {
			risk = "预测越线"
		}
		days = append(days, []any{f.Day, nil, f.Value, f.Low, f.High, f.Model, float64(f.Tests), f.MAE, risk})
	}
	add("实际与预测", []string{"业务日", "实际值", "预测值", "误差带下沿", "误差带上沿", "预测方法", "回测次数", "平均绝对误差", "预警判断"}, days)
	return workbook(names, pages)
}
