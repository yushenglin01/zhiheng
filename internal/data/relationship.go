package data

import (
	"bytes"
	"encoding/csv"
	"io"
	"strings"
	"zhiheng/internal/core"
)

// Multiplicity is measured from the snapshots, not inferred from indexes.
// Never materialize the join or expose the actual values of the keys.
type Relationship struct {
	LeftKeys     int   `json:"leftKeys"`
	RightKeys    int   `json:"rightKeys"`
	MissingLeft  int   `json:"missingLeft"`
	MissingRight int   `json:"missingRight"`
	LeftOnly     int   `json:"leftOnly"`
	RightOnly    int   `json:"rightOnly"`
	Multiplying  int   `json:"multiplying"`
	Joined       int64 `json:"joined"`
	LeftRepeats  int   `json:"leftRepeats"`
	RightRepeats int   `json:"rightRepeats"`
}

func keyCounts(s Snapshot, keys []string) (map[string]int, int, error) {
	indices := []int{}
	used := map[string]bool{}
	for _, k := range keys {
		if used[k] {
			return nil, 0, core.Bad("关联字段重复")
		}
		used[k] = true
		for i, c := range s.Columns {
			if c.Key == k {
				indices = append(indices, i)
				break
			}
		}
	}
	if len(indices) != len(keys) {
		return nil, 0, core.Bad("关联字段不在当前数据源中")
	}
	counts := map[string]int{}
	missing := 0
	r := csv.NewReader(bytes.NewReader(s.Raw))
	if head, e := r.Read(); e != nil || len(head) != len(s.Columns) {
		return nil, 0, core.Bad("快照不可用")
	}
	for {
		row, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, 0, core.Bad("快照格式不正确")
		}
		var combined strings.Builder
		valid := true
		for _, idx := range indices {
			v := strings.TrimSpace(row[idx])
			if s.Columns[idx].Type == "date" {
				v = dateOnly(v)
			}
			if v == "" {
				valid = false
				break
			}
			combined.WriteString(v)
			combined.WriteByte(0)
		}
		if valid {
			counts[combined.String()]++
		} else {
			missing++
		}
	}
	return counts, missing, nil
}

func CheckRelationship(left, right Snapshot, keys, others []string) (Relationship, error) {
	var out Relationship
	if len(keys) < 1 || len(keys) > 12 || len(keys) != len(others) {
		return out, core.Bad("请为两份数据选择 1 至 12 对关联列")
	}
	a, missing, e := keyCounts(left, keys)
	if e != nil {
		return out, e
	}
	out.LeftKeys, out.MissingLeft = len(a), missing
	b, missing, e := keyCounts(right, others)
	if e != nil {
		return out, e
	}
	out.RightKeys, out.MissingRight = len(b), missing
	for k, n := range a {
		if n > 1 {
			out.LeftRepeats++
		}
		m := b[k]
		if m == 0 {
			out.LeftOnly++
			continue
		}
		if n > 1 && m > 1 {
			out.Multiplying++
		}
		out.Joined += int64(n) * int64(m)
	}
	for k, n := range b {
		if n > 1 {
			out.RightRepeats++
		}
		if a[k] == 0 {
			out.RightOnly++
		}
	}
	return out, nil
}
