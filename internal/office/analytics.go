package office

import (
	"fmt"
	"math/big"
	"strings"
	"unicode/utf16"

	"zhiheng/internal/core"
)

// The first worksheet explains the scope, the measures and the period.
// Every following worksheet is a rectangular table which can be reconciled
// directly. Names are always unique even if Excel has to truncate a label.
func analyticsTab(index int, previous bool, group string) string {
	period := "本期"
	if previous {
		period = "前期"
	}
	name := fmt.Sprintf("%02d %s · ", index, period)
	units := len(utf16.Encode([]rune(name)))
	for _, r := range group {
		if strings.ContainsRune("[]:*?/\\'", r) {
			r = '·'
		}
		units += utf16.RuneLen(r)
		if units > 31 {
			break
		}
		name += string(r)
	}
	return strings.TrimSpace(name)
}

func AnalyticsWorkbook(title string, dimensions []core.Dimension, current, prior []core.Result, insights []string, lineage ...string) ([]byte, error) {
	if !core.Text(title, 60) || len(current) < 1 || len(current) > 4 || len(prior) > 0 && len(prior) != len(current) {
		return nil, core.Conflict
	}
	ref := current[0]
	comparing := len(prior) > 0
	dimName := func(k string) string {
		switch k {
		case "":
			return "统计范围"
		case "day":
			return "日期"
		}
		for _, d := range dimensions {
			if d.Key == k {
				return d.Name
			}
		}
		return ""
	}
	tabs := []string{"报表概览"}
	pages := []string{""}
	for i, period := range [][]core.Result{current, prior} {
		for j, r := range period {
			if r.Limited || len(r.Rows) > 500 || len(r.Metrics) < 1 || len(r.Metrics) > 8 || r.Version != ref.Version || r.Plan.Source != ref.Plan.Source || r.Plan.Group != current[j].Plan.Group {
				return nil, core.Conflict
			}
			heading := dimName(r.Plan.Group)
			if heading == "" {
				return nil, core.Conflict
			}
			name := heading
			switch r.Plan.Group {
			case "day":
				name = "每日趋势"
			case "":
				name = "汇总"
			}
			tabs = append(tabs, analyticsTab(len(tabs), i == 1, name))
			pages = append(pages, detailForGroup(&r, heading))
		}
	}
	s := new(sheet)
	s.WriteString(`<worksheet xmlns="` + sheetNS + `"><sheetViews><sheetView workbookViewId="0" showGridLines="0"><pane ySplit="2" topLeftCell="A3" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols><col min="1" max="1" width="31" customWidth="1"/><col min="2" max="4" width="27" customWidth="1"/></cols><sheetData>`)
	var merged []int
	note := func(label, value string, style int) {
		first := s.row + 1
		s.note(label, value, style)
		for row := first; row <= s.row; row++ {
			merged = append(merged, row)
		}
	}
	note("知衡 · 智能报表", title, 1)
	if len(lineage) == 0 {
		note("数据源与范围", fmt.Sprintf("%s · v%d · %s", ref.SourceName, ref.Version, ref.Scope), 2)
	} else {
		note("可见范围", ref.Scope, 2)
	}
	note("本期", ref.Plan.From+" 至 "+ref.Plan.To, 0)
	if comparing {
		note("前期", prior[0].Plan.From+" 至 "+prior[0].Plan.To, 0)
	}
	if ref.Plan.FilterBy != "" {
		note("筛选", dimName(ref.Plan.FilterBy)+" = "+ref.Plan.FilterValue, 0)
	}
	s.line(32)
	s.text(0, "指标与单位", 1)
	s.text(1, "本期", 1)
	if comparing {
		s.text(2, "前期", 1)
		s.text(3, "变化量", 1)
	} else {
		s.text(2, "", 1)
		s.text(3, "", 1)
	}
	amount := func(col int, n string, style int) *big.Rat {
		value, ok := new(big.Rat).SetString(n)
		if !ok {
			s.text(col, "—", 0)
			return nil
		}
		fmt.Fprintf(s, `<c r="%c%d" s="%d" t="n"><v>%s</v></c>`, 'A'+col, s.row, style, n)
		return value
	}
	for _, m := range ref.Metrics {
		s.line(36)
		s.text(0, metricHeading(m), 2)
		style := 0
		if m.Unit == "元" || m.Unit == "%" {
			style = 3
		}
		now, _ := numeric(ref.Total[m.Key])
		a := amount(1, now, style)
		if comparing {
			old, _ := numeric(prior[0].Total[m.Key])
			b := amount(2, old, style)
			if a != nil && b != nil {
				amount(3, new(big.Rat).Sub(a, b).FloatString(8), style)
			} else {
				s.text(3, "—", 0)
			}
		}
	}
	if comparing {
		note("变化量说明", "本期减前期。百分比指标的变化用百分点表示。空白或破折号代表缺少可计算值。", 0)
	}
	if len(insights) > len(ref.Metrics) {
		for _, line := range insights[len(ref.Metrics):] {
			note("分组变化", line, 0)
		}
	}
	note("指标口径", "合计由 Rill 在当前范围独立计算。比率、平均值和去重数不能按分组直接相加。", 2)
	for _, m := range ref.Metrics {
		text := m.Note
		if text == "" {
			text = map[string]string{"sum": "求和", "count": "记录数", "avg": "平均值", "distinct": "去重计数", "ratio": "两列合计之比", "difference": "两列合计之差", "max": "最大值", "min": "最小值"}[m.Agg]
		}
		if m.Aliases != "" {
			text += "　·　别名 " + m.Aliases
		}
		note(m.Name, text, 0)
	}
	for _, line := range lineage {
		note("来源与关联", line, 0)
	}
	note("工作表", "请按日期与分组核对以下明细。历史报表对账时，选择对应明细表，表头为第 1 行。", 2)
	for _, name := range tabs[1:] {
		note("明细", name, 0)
	}
	note("内部资料", "本文件按下载人的授权范围重新计算，请遵守内部资料管理要求。", 2)
	fmt.Fprintf(s, `</row></sheetData><mergeCells count="%d">`, len(merged))
	for _, n := range merged {
		fmt.Fprintf(s, `<mergeCell ref="B%d:D%d"/>`, n, n)
	}
	s.WriteString(`</mergeCells></worksheet>`)
	pages[0] = s.String()
	return workbook(tabs, pages)
}
