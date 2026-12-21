package office

import (
	"regexp"
	"strings"
)

// Leave the source visible in the report and offer editable cells for each
// Markdown table. Malformed tables stay literal. Never infer formulas or URLs.
var separator = regexp.MustCompile("^:?-{3,}:?$")

func markdownTables(text string) [][][]string {
	var tables [][][]string
	lines := strings.Split(text, "\n")
	split := func(s string) []string {
		if !strings.Contains(s, "|") {
			return nil
		}
		cols := strings.Split(strings.Trim(strings.TrimSpace(s), "|"), "|")
		for i := range cols {
			cols[i] = strings.TrimSpace(cols[i])
		}
		return cols
	}
	for i := 1; i+1 < len(lines) && len(tables) < 12; i++ {
		markers := split(lines[i])
		if len(markers) < 2 || len(markers) > 20 {
			continue
		}
		valid := true
		for _, m := range markers {
			if !separator.MatchString(m) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		head := split(lines[i-1])
		if len(head) != len(markers) {
			continue
		}
		rows := [][]string{head}
		for i+1 < len(lines) {
			cols := split(lines[i+1])
			if len(cols) != len(head) {
				break
			}
			rows = append(rows, cols)
			i++
		}
		if len(rows) > 1 && len(rows) <= 501 {
			tables = append(tables, rows)
		}
	}
	return tables
}
func textSheet(rows [][]string) string {
	s := startSheet(len(rows[0])-1, true)
	for i, cols := range rows {
		s.line(32)
		style := 0
		if i == 0 {
			style = 1
		}
		for j, cell := range cols {
			s.text(j, cell, style)
		}
	}
	return s.finish()
}
