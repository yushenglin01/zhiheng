package data

import (
	"bytes"
	"encoding/csv"
	"io"
	"regexp"
	"slices"
	"strings"

	"zhiheng/internal/core"
)

// Profile deliberately has no raw samples. Only a closed vocabulary of
// transaction states can leave the profiler, even for a column named status.
type Profile struct {
	Rows   int            `json:"rows"`
	Fields []FieldProfile `json:"fields"`
}
type FieldProfile struct {
	core.Column
	NativeType string   `json:"nativeType,omitempty"`
	Comment    string   `json:"comment,omitempty"`
	KeyRole    string   `json:"keyRole,omitempty"`
	Empty      int      `json:"empty"`
	Distinct   int      `json:"distinct"`
	Capped     bool     `json:"capped,omitempty"`
	First      string   `json:"first,omitempty"`
	Last       string   `json:"last,omitempty"`
	States     []string `json:"states,omitempty"`
	Other      bool     `json:"otherStates,omitempty"`
}

const distinctCap = 4096

var stateName = regexp.MustCompile(`(?i)(?:status|state|状态|是否成功|结果|^(?:is_paid|paid_flag)$)`)
var knownState = regexp.MustCompile(`(?i)^(?:0|1|2|true|false|yes|no|ok|paid|unpaid|success|succeeded|successful|refunded|refund|failed|failure|pending|completed?|cancelled|canceled|settled|processing|closed|open|active|inactive|是|否|交易成功|支付成功|已支付|已付款|成功|失败|支付失败|退款|已退款|未付款|未支付|待支付|已取消|已完成|处理中|已关闭)$`)

func Describe(s Snapshot) (Profile, error) {
	var p Profile
	r := csv.NewReader(bytes.NewReader(s.Raw))
	head, err := r.Read()
	if err != nil || len(head) != len(s.Columns) {
		return p, core.Bad("数据快照已损坏，请重新接入")
	}
	seen := make([]map[string]bool, len(head))
	states := make([]bool, len(head))
	for i, c := range s.Columns {
		p.Fields = append(p.Fields, FieldProfile{Column: c})
		seen[i] = map[string]bool{}
		states[i] = stateName.MatchString(c.Name)
	}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return p, core.Bad("快照格式不正确")
		}
		p.Rows++
		for i, raw := range row {
			f := &p.Fields[i]
			v := strings.TrimSpace(raw)
			if v == "" {
				f.Empty++
				continue
			}
			if f.Type == "date" {
				dt := dateOnly(v)
				if dt != "" && (f.First == "" || dt < f.First) {
					f.First = dt
				}
				if dt > f.Last {
					f.Last = dt
				}
			}
			if !f.Capped && !seen[i][v] {
				if len(seen[i]) == distinctCap {
					f.Capped = true
					seen[i] = nil
				} else {
					seen[i][v] = true
					f.Distinct++
				}
			}
			if states[i] && !slices.Contains(f.States, v) {
				if len(f.States) < 8 && knownState.MatchString(v) {
					f.States = append(f.States, v)
				} else {
					f.Other = true
				}
			}
		}
	}
	for i := range p.Fields {
		slices.Sort(p.Fields[i].States)
	}
	return p, nil
}
