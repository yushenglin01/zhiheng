package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Err struct {
	Status int
	Reason string
}

func (e *Err) Error() string            { return e.Reason }
func Fail(status int, msg string) error { return &Err{status, msg} }
func Bad(msg string) error              { return Fail(400, msg) }

var Denied = Fail(403, "没有此操作或数据的访问权限")
var Conflict = Fail(409, "版本已更新，请刷新后重试")
var Missing = Fail(404, "记录不存在或已不可用")
var EngineDown = Fail(503, "指标引擎暂时不可用，请稍后重试")

func Public(err error) (int, string) {
	var e *Err
	if errors.As(err, &e) {
		return e.Status, e.Reason
	}
	return 500, "服务暂时不可用，请根据请求编号联系管理员"
}
func JSON(x any) string {
	b, e := json.Marshal(x)
	if e != nil {
		panic(e)
	}
	return string(b)
}

type Actor struct {
	SpaceName  string         `json:"spaceName,omitempty" gorm:"-"`
	SpaceID    int64          `json:"spaceId,omitempty"`
	SpaceRole  string         `json:"spaceRole,omitempty"`
	Access     *Authorization `json:"-" gorm:"-"`
	Action     string         `json:"-" gorm:"-"`
	Filter     *RowFilter     `json:"-" gorm:"-"`
	SSO        bool           `json:"sso,omitempty" gorm:"-"`
	Issuer     string         `json:"-" gorm:"-"`
	ID         int64          `json:"id"`
	Login      string         `json:"login"`
	Name       string         `json:"name"`
	Role       string         `json:"role"`
	Dept       string         `json:"department"`
	Active     bool           `json:"active"`
	Revision   int64          `json:"revision"`
	MustChange bool           `json:"mustChange"`
}

func (a Actor) Admin() bool { return a.Active && a.Role == "admin" }
func (a Actor) Allows(level string) bool {
	return a.Active && Level(a.Role) && Level(level) && (a.Admin() || level == "member" || level == "manager" && a.Role == "manager")
}
func (a Actor) Valid() bool {
	return slices.Contains([]string{"admin", "manager", "member"}, a.Role) && Text(a.Name, 48) && a.Dept != "*" && Text(a.Dept, 48) && regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,47}$").MatchString(a.Login)
}
func Text(s string, max int) bool {
	return strings.TrimSpace(s) == s && s != "" && utf8.RuneCountInString(s) <= max && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) == -1
}

type Column struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Type string `json:"type"`
}
type Metric struct {
	Aliases    string `json:"aliases,omitempty"`
	Divisor    int    `json:"divisor,omitempty"`
	WhereField string `json:"whereField,omitempty"`
	WhereValue string `json:"whereValue,omitempty"`
	Key        string `json:"key"`
	Name       string `json:"name"`
	Agg        string `json:"agg"`
	Field      string `json:"field"`
	Denom      string `json:"denominator"`
	Unit       string `json:"unit"`
	Level      string `json:"level"`
	Note       string `json:"note"`
}
type Dimension struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Level   string `json:"level"`
	Aliases string `json:"aliases,omitempty"`
}

// Business is the reviewed context of a source version. Keep the physical
// grain and the free-form source description inside the management boundary.
type Business struct {
	Topic    string   `json:"topic"`
	Grain    string   `json:"grain"`
	Calendar string   `json:"calendar"`
	UniqueBy []string `json:"uniqueBy,omitempty"`
}
type Spec struct {
	Business    *Business   `json:"business,omitempty"`
	Owner       string      `json:"ownerField,omitempty"`
	Audience    string      `json:"audience,omitempty"`
	Departments []string    `json:"departments,omitempty"`
	Date        string      `json:"dateField"`
	Dept        string      `json:"deptField"`
	Dimensions  []Dimension `json:"dimensions"`
	Metrics     []Metric    `json:"metrics"`
}

func (s Spec) For(a Actor) Spec {
	r := Spec{Dimensions: []Dimension{}, Metrics: []Metric{}}
	if !a.Admin() && s.Audience != "" && (s.Audience != "selected" || !slices.Contains(s.Departments, a.Dept)) {
		return r
	}
	if a.Admin() {
		r.Business = s.Business
		r.Audience = s.Audience
		r.Departments = s.Departments
		r.Date = s.Date
		r.Dept = s.Dept
		r.Owner = s.Owner
	}
	for _, d := range s.Dimensions {
		if a.Allows(d.Level) {
			r.Dimensions = append(r.Dimensions, d)
		}
	}
	for _, m := range s.Metrics {
		if a.Allows(m.Level) {
			if !a.Admin() {
				m.Field = ""
				m.Denom = ""
				m.WhereField, m.WhereValue = "", ""
			}
			r.Metrics = append(r.Metrics, m)
		}
	}
	return r
}
func (s Spec) Metric(k string) (Metric, bool) {
	for _, m := range s.Metrics {
		if m.Key == k {
			return m, true
		}
	}
	return Metric{}, false
}
func (s Spec) Dimension(k string) (Dimension, bool) {
	for _, d := range s.Dimensions {
		if d.Key == k {
			return d, true
		}
	}
	return Dimension{}, false
}

var MetricKey = regexp.MustCompile("^[a-z][a-z0-9_]{0,38}$")
var FieldKey = regexp.MustCompile("^c[0-9]{1,3}$")

func label(s string) bool { return Text(s, 40) && !strings.ContainsAny(s, "{}") }
func Level(s string) bool { return s == "member" || s == "manager" || s == "admin" }
func (s Spec) Validate(cols []Column) error {
	if (s.Audience != "" && s.Audience != "admin" && s.Audience != "selected") || (s.Audience == "selected") != (len(s.Departments) > 0) || len(s.Departments) > 100 {
		return Bad("请指定 1 到 100 个授权部门，或选择其他访问范围")
	}
	depts := map[string]bool{}
	for _, d := range s.Departments {
		if !Text(d, 48) || d == "*" || depts[d] {
			return Bad("数据源的授权部门无效或重复")
		}
		depts[d] = true
	}
	fields := map[string]string{}
	for _, c := range cols {
		if !FieldKey.MatchString(c.Key) || fields[c.Key] != "" || !slices.Contains([]string{"date", "text", "number"}, c.Type) {
			return Bad("字段编码不合法")
		}
		fields[c.Key] = c.Type
	}
	if s.Owner != "" && (s.Owner == s.Date || s.Owner == s.Dept || fields[s.Owner] != "text") {
		return Bad("本人范围需要独立的文本账号列")
	}
	if err := s.validateDictionary(fields); err != nil {
		return err
	}
	if fields[s.Date] != "date" || s.Date == s.Dept || fields[s.Dept] == "" {
		return Bad("请选择有效的日期列与独立的部门列")
	}
	if len(s.Metrics) < 1 || len(s.Metrics) > 40 || len(s.Dimensions) > 20 {
		return Bad("支持 1 至 40 个指标，最多 20 个维度")
	}
	names := map[string]bool{}
	seen := map[string]bool{"day": true, "event_time": true, "scope_dept": true, "facts": true, "metrics": true, "raw": true, "business_day": true}
	for _, d := range s.Dimensions {
		if fields[d.Key] == "" || d.Key == s.Date || !Level(d.Level) || !label(d.Name) || seen[d.Key] || names[d.Name] {
			return Bad("维度名或映射不合法，请检查重复字段")
		}
		names[d.Name] = true
		seen[d.Key] = true
	}
	for _, m := range s.Metrics {
		if !MetricKey.MatchString(m.Key) || FieldKey.MatchString(m.Key) || seen[m.Key] || !Level(m.Level) || !label(m.Name) || names[m.Name] || utf8.RuneCountInString(m.Unit) > 10 || utf8.RuneCountInString(m.Note) > 200 || strings.ContainsAny(m.Note+m.Unit, "\x00\r\n") {
			return Bad("指标编码、名称或可见范围不合法，请检查重复项")
		}
		seen[m.Key] = true
		names[m.Name] = true
		switch m.Agg {
		case "count":
			if m.Field != "" {
				return Bad("计数不需要指定字段")
			}
		case "distinct":
			if fields[m.Field] == "" {
				return Bad("请选择去重字段")
			}
		case "sum", "avg", "min", "max", "ratio", "difference":
			if m.Field == s.Dept || m.Denom == s.Dept {
				return Bad("部门列不能参与算术运算")
			}
			if fields[m.Field] != "number" {
				return Bad(fmt.Sprintf("指标「%s」需要数值字段", m.Name))
			}
		default:
			return Bad("不支持该聚合方式")
		}
		if m.Agg == "ratio" || m.Agg == "difference" {
			if fields[m.Denom] != "number" || m.Denom == m.Field {
				return Bad("请选择两个不同的数值字段")
			}
		} else if m.Denom != "" {
			return Bad("当前聚合方式不接受第二字段")
		}
	}
	return nil
}

type Plan struct {
	Source      int64    `json:"sourceId"`
	Metrics     []string `json:"metrics"`
	Group       string   `json:"group"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	FilterBy    string   `json:"filterBy"`
	FilterValue string   `json:"filterValue"`
}

func (p Plan) Check(s Spec) error {
	if p.Source < 1 || len(p.Metrics) == 0 || len(p.Metrics) > 8 {
		return Bad("请选择 1 至 8 个指标")
	}
	keys := map[string]bool{}
	for _, k := range p.Metrics {
		if _, ok := s.Metric(k); !ok {
			return Denied
		}
		if keys[k] {
			return Bad("指标重复")
		}
		keys[k] = true
	}
	if _, ok := s.Dimension(p.Group); p.Group != "" && p.Group != "day" && !ok {
		return Denied
	}
	if p.FilterBy != "" {
		if _, ok := s.Dimension(p.FilterBy); !ok {
			return Denied
		}
		if !Text(p.FilterValue, 120) {
			return Bad("筛选值不能为空")
		}
	} else if p.FilterValue != "" {
		return Bad("缺少筛选字段")
	}
	a, e1 := time.Parse(time.DateOnly, p.From)
	b, e2 := time.Parse(time.DateOnly, p.To)
	if e1 != nil || e2 != nil || a.Year() < 1 || b.Year() >= 9999 || b.Before(a) || b.Sub(a) > 365*24*time.Hour {
		return Bad("日期区间应在 1 至 366 天内")
	}
	return nil
}

type Row map[string]any
type Result struct {
	Plan       Plan      `json:"plan"`
	Title      string    `json:"title"`
	SourceName string    `json:"sourceName"`
	Version    int64     `json:"version"`
	AsOf       time.Time `json:"asOf"`
	Scope      string    `json:"scope"`
	Metrics    []Metric  `json:"metrics"`
	Rows       []Row     `json:"rows"`
	Total      Row       `json:"total"`
	Limited    bool      `json:"limited"`
}
