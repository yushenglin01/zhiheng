package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"reflect"
	"slices"
	"strings"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type roleView struct {
	Delegable bool `json:"delegable"`
	access.Role
	Grant core.Grant `json:"grant"`
	Count int        `json:"count"`
}

func (a *App) roles(r *request) (any, error) {
	var roles []struct {
		access.Role
		Count int
	}
	err := r.DB.Table("access_roles r").Select("r.*,(SELECT count(*) FROM access_members WHERE role_id=r.id) AS count").Order("builtin DESC, id").Scan(&roles).Error
	if err != nil {
		return nil, err
	}
	out := []roleView{}
	for _, v := range roles {
		g, e := v.Grant()
		if e != nil {
			return nil, e
		}
		canGrant := delegable(r.Actor, g)
		if !access.HasAny(r.Actor, "system:role:view|system:policy:view") {
			g = core.Grant{}
		}
		out = append(out, roleView{canGrant, v.Role, g, v.Count})
	}
	return out, nil
}

type selectorItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type fieldOption struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Level string `json:"level"`
}
type sourceOption struct {
	selectorItem
	Metrics    []fieldOption `json:"metrics"`
	Dimensions []fieldOption `json:"dimensions"`
}

func sourceOptions(db *gorm.DB) ([]sourceOption, error) {
	var items []struct {
		ID         int64
		Name, Spec string
	}
	if err := db.Raw("SELECT s.id,s.name,coalesce(r.spec,'{}') AS spec FROM sources s LEFT JOIN releases r ON r.id=s.current_id ORDER BY s.id").Scan(&items).Error; err != nil {
		return nil, err
	}
	list := []sourceOption{}
	for _, s := range items {
		option := sourceOption{selectorItem: selectorItem{s.ID, s.Name}, Metrics: []fieldOption{}, Dimensions: []fieldOption{}}
		var raw core.Spec
		if e := json.Unmarshal([]byte(s.Spec), &raw); e != nil {
			return nil, e
		}
		for _, m := range raw.Metrics {
			option.Metrics = append(option.Metrics, fieldOption{m.Key, m.Name, m.Level})
		}
		for _, d := range raw.Dimensions {
			option.Dimensions = append(option.Dimensions, fieldOption{d.Key, d.Name, d.Level})
		}
		list = append(list, option)
	}
	return list, nil
}
func (a *App) catalog(r *request) (any, error) {
	deps := map[string][]string{}
	for _, code := range access.AllCodes() {
		if d := access.Dependencies(code); len(d) > 0 {
			deps[code] = d
		}
	}
	res := obj{"pages": access.Pages, "dependencies": deps, "sources": []sourceOption{}, "documents": []selectorItem{}, "agents": []selectorItem{}}
	if access.HasAny(r.Actor, "system:role:grant|system:user:grant|system:policy:view") {
		sources, e := sourceOptions(r.DB)
		if e != nil {
			return nil, e
		}
		res["sources"] = sources
		docs := []selectorItem{}
		if e = r.DB.Table("documents").Select("id,title AS name").Order("id DESC").Find(&docs).Error; e != nil {
			return nil, e
		}
		res["documents"] = docs
		employees := []selectorItem{}
		if e = r.DB.Table("ai_agents").Select("id,name").Order("id").Find(&employees).Error; e != nil {
			return nil, e
		}
		res["agents"] = employees
	}
	return res, nil
}
func unique[T comparable](ids []T) bool {
	seen := map[T]bool{}
	for _, v := range ids {
		if seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func existsAll(tx *gorm.DB, table string, ids []int64) bool {
	if len(ids) == 0 {
		return true
	}
	var count int64
	return len(ids) <= 1000 && unique(ids) && tx.Table(table).Where("id IN ?", ids).Count(&count).Error == nil && count == int64(len(ids))
}
func validateLimits(tx *gorm.DB, l core.Limits) error {
	if len(l.Sources) > 256 || !l.Selected && len(l.Sources) != 0 {
		return core.Bad("请检查数据源授权方式")
	}
	if !existsAll(tx, "documents", l.Documents) {
		return core.Bad("知识文档不存在或重复")
	}
	if !existsAll(tx, "ai_agents", l.Agents) {
		return core.Bad("未注册的智能体")
	}
	if len(l.Sources) == 0 {
		return nil
	}
	choices, e := sourceOptions(tx)
	if e != nil {
		return e
	}
	avail := map[int64]sourceOption{}
	for _, s := range choices {
		avail[s.ID] = s
	}
	for _, s := range l.Sources {
		c, ok := avail[s.ID]
		if !ok {
			return core.Bad("数据源不存在或重复")
		}
		delete(avail, s.ID)
		match := func(keys []string, options []fieldOption) bool {
			if !unique(keys) {
				return false
			}
			for _, k := range keys {
				if !slices.ContainsFunc(options, func(f fieldOption) bool { return f.Key == k }) {
					return false
				}
			}
			return true
		}
		if !match(s.Metrics, c.Metrics) || !match(s.Dimensions, c.Dimensions) {
			return core.Bad("指标或维度已改变，请刷新后再试")
		}
	}
	return nil
}
func validateGrant(tx *gorm.DB, g core.Grant) error {
	if e := access.ValidateCodes(g.Codes); e != nil {
		return e
	}
	if !core.Level(g.Clearance) || !slices.Contains([]string{"all", "department", "tree", "selected", "self"}, g.Scope) {
		return core.Bad("请指定数据范围和可见级别")
	}
	if g.Scope == "selected" {
		var count int64
		if len(g.Departments) < 1 || len(g.Departments) > 100 || !unique(g.Departments) {
			return core.Bad("请选择 1 至 100 个不重复的部门")
		}
		if e := tx.Model(&department{}).Where("active AND dept_key IN ?", g.Departments).Count(&count).Error; e != nil {
			return e
		}
		if count != int64(len(g.Departments)) {
			return core.Bad("部门不存在或已停用")
		}
	} else if len(g.Departments) > 0 {
		return core.Bad("请清除其他范围的指定部门")
	}
	return validateLimits(tx, g.Limits)
}

// Delegated administrators can only manage department-local, non-privileged
// subsets of an unrestricted department grant. Never delegate the administrator
// role, system management, source administration or broader data visibility.
func delegable(u core.Actor, g core.Grant) bool {
	if u.Admin() {
		return true
	}
	if g.Scope != "department" || g.Clearance != "member" || u.Access.Limits.Selected || u.Access.Limits.Documents != nil || u.Access.Limits.Agents != nil {
		return false
	}
	for _, c := range g.Codes {
		if strings.HasPrefix(c, "system:") || strings.HasPrefix(c, "data:") || strings.HasPrefix(c, "ai:") {
			return false
		}
	}
	for _, owned := range u.Access.Grants {
		if owned.Selected || owned.Documents != nil || owned.Agents != nil || owned.Scope != "department" {
			continue
		}
		if !slices.ContainsFunc(g.Codes, func(c string) bool { return !owned.Has(c) }) {
			return true
		}
	}
	return false
}
func (a *App) saveRole(r *request) (any, error) {
	var p roleView
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	create := r.Request.Method == "POST"
	if !identifier.MatchString(p.Code) || !core.Text(p.Name, 48) || p.Note != "" && !core.Text(p.Note, 200) || slices.Contains([]string{"admin", "manager", "member"}, p.Code) {
		return nil, core.Bad("请输入有效的自定义角色名称和小写英文开头的编码，保留角色不可改动")
	}
	p.Builtin = false
	p.Grant.Code = p.Code
	if p.Grant.Codes == nil {
		p.Grant.Codes = []string{}
	}
	slices.Sort(p.Grant.Codes)
	err := r.manage(func(tx *gorm.DB) error {
		if err := validateGrant(tx, p.Grant); err != nil {
			return err
		}
		p.Policy = core.JSON(p.Grant)
		action := "role.create"
		var changes string
		var previous *policySnapshot
		if create {
			if !r.Actor.Can("system:role:grant") && len(p.Grant.Codes) > 0 || !delegable(r.Actor, p.Grant) {
				return core.Denied
			}
			p.ID = 0
			p.Revision = 1
		} else {
			var old access.Role
			if e := tx.First(&old, r.ID()).Error; e != nil {
				return e
			}
			if old.Builtin || old.Code != p.Code {
				return core.Denied
			}
			if p.Revision != old.Revision {
				return core.Conflict
			}
			before, e := old.Grant()
			if e != nil {
				return e
			}
			previous = roleState(old, before)
			changed := !reflect.DeepEqual(before, p.Grant)
			if changed && !r.Actor.Can("system:role:grant") {
				return core.Denied
			}
			if (p.Name != old.Name || p.Note != old.Note || p.Active != old.Active) && !r.Actor.Can("system:role:update") {
				return core.Denied
			}
			if !delegable(r.Actor, before) || !delegable(r.Actor, p.Grant) {
				return core.Denied
			}
			if !r.Actor.Admin() {
				var n int64
				if e = tx.Raw("SELECT count(*) FROM access_members m JOIN users u ON u.id=m.user_id WHERE m.role_id=? AND (u.id=? OR u.dept<>?)", old.ID, r.Actor.ID, r.Actor.Dept).Scan(&n).Error; e != nil {
					return e
				}
				if n > 0 {
					return core.Denied
				}
			}
			p.ID = old.ID
			p.Revision++
			action = "role.update"
			if changed || old.Active != p.Active {
				if e = invalidateUsers(tx, tx.Table("access_members").Select("user_id").Where("role_id=?", old.ID)); e != nil {
					return e
				}
				action = "role.grant"
				changes = fmt.Sprintf(" · %s → %s · %d → %d 项", before.Scope, p.Grant.Scope, len(before.Codes), len(p.Grant.Codes))
			}
		}
		if e := tx.Save(&p.Role).Error; e != nil {
			return e
		}
		return r.auditAccess(tx, action, fmt.Sprintf("%s · %s · v%d · 启用=%t%s", p.Name, p.Code, p.Revision, p.Active, changes), previous, roleState(p.Role, p.Grant))
	})
	p.Delegable = delegable(r.Actor, p.Grant)
	return p, err
}
func (a *App) removeRole(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		var role access.Role
		if err := tx.First(&role, r.ID()).Error; err != nil {
			return err
		}
		if role.Builtin {
			return core.Denied
		}
		if rev != role.Revision {
			return core.Conflict
		}
		g, e := role.Grant()
		if e != nil {
			return e
		}
		if !delegable(r.Actor, g) {
			return core.Denied
		}
		var n int64
		if err := tx.Model(&access.Member{}).Where("role_id=?", role.ID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return core.Bad("请先解除该角色与用户的关联")
		}
		if err := tx.Delete(&role).Error; err != nil {
			return err
		}
		return r.auditAccess(tx, "role.delete", role.Code, roleState(role, g), nil)
	})
}

var previewActions = []string{"bi:query:execute", "bi:query:export", "bi:ask:execute", "bi:report:view", "bi:report:send", "bi:report:run", "bi:report:create", "bi:report:update", "bi:pivot:execute", "bi:card:create", "task:task:create"}

func previewable(action string) bool { return slices.Contains(previewActions, action) }

func (a *App) effective(r *request) (any, error) {
	var u store.User
	if err := r.DB.First(&u, r.ID()).Error; err != nil {
		return nil, err
	}
	if !u.Active || u.MustChange {
		return obj{"user": u.Actor, "codes": []string{}, "grants": []core.Grant{}, "sources": []obj{}, "reason": "账号未启用或等待首次改密"}, nil
	}
	if err := access.Resolve(r.DB, &u.Actor); err != nil {
		if err == core.Denied {
			return obj{"user": u.Actor, "codes": []string{}, "grants": []core.Grant{}, "sources": []obj{}, "reason": "未分配有效角色"}, nil
		}
		return nil, err
	}
	views := []obj{}
	var rows []struct {
		ID         int64
		Name, Spec string
	}
	if e := r.DB.Raw("SELECT s.id,s.name,r.spec FROM sources s JOIN releases r ON r.id=s.current_id ORDER BY s.id").Scan(&rows).Error; e != nil {
		return nil, e
	}
	for _, v := range rows {
		var spec core.Spec
		if err := json.Unmarshal([]byte(v.Spec), &spec); err != nil {
			return nil, err
		}
		for _, code := range previewActions {
			scoped := spec.Catalog(u.WithAction(code), v.ID)
			if len(scoped.Metrics) == 0 {
				continue
			}
			for i := range scoped.Metrics {
				scoped.Metrics[i].Field = ""
				scoped.Metrics[i].Denom = ""
			}
			views = append(views, obj{"id": v.ID, "name": v.Name, "action": code, "metrics": scoped.Metrics, "dimensions": scoped.Dimensions})
		}
	}
	return obj{"user": u.Actor, "codes": u.Access.Codes, "grants": u.Access.Grants, "limits": u.Access.Limits, "sources": views}, nil
}
