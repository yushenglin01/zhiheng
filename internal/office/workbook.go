package office

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/core"
)

type Table struct {
	Name    string
	Head    []string
	Rows    [][]string
	Numbers []int
}

var decimalCell = regexp.MustCompile("^-?[0-9]{1,15}([.][0-9]{1,8})?$")

func Workbook(title string, tables []Table) ([]byte, error) {
	if len(tables) == 0 || len(tables) > 30 {
		return nil, core.Bad("工作表数量无效")
	}
	names := []string{}
	pages := []string{}
	bytes := 0
	for _, t := range tables {
		if !core.Text(t.Name, 30) || strings.ContainsAny(t.Name, "[]:*?/\\") || slices.Contains(names, t.Name) || len(t.Head) < 2 || len(t.Head) > 26 || len(t.Rows) > 20000 {
			return nil, core.Bad("请缩短报告时间范围")
		}
		s := startSheet(len(t.Head)-1, true)
		s.line(30)
		s.text(0, t.Name, 1)
		s.text(1, title, 2)
		s.line(30)
		for col, label := range t.Head {
			s.text(col, label, 1)
		}
		for i, row := range t.Rows {
			if len(row) != len(t.Head) {
				return nil, core.Conflict
			}
			s.line(32)
			for col, value := range row {
				if utf8.RuneCountInString(value) > 16000 {
					return nil, core.Bad("单元格超长，请缩短期间或关闭会话正文")
				}
				if slices.Contains(t.Numbers, col) && decimalCell.MatchString(value) {
					fmt.Fprintf(s, `<c r="%c%d" s="%d" t="n"><v>%s</v></c>`, 'A'+col, s.row, 2*(i%2), value)
				} else {
					s.text(col, value, 2*(i%2))
				}
			}
			if s.Len()+bytes > 24<<20 {
				return nil, core.Bad("报告超过上限，请缩短时间范围")
			}
		}
		names = append(names, t.Name)
		pages = append(pages, s.finish())
		bytes += s.Len()
	}
	return workbook(names, pages)
}
