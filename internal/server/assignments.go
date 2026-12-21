package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"slices"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type assignment struct {
	RoleIDs     []int64     `json:"roleIds"`
	PositionIDs []int64     `json:"positionIds"`
	Limits      core.Limits `json:"limits"`
	Archived    bool        `json:"archived"`
}

func readAssignments(tx *gorm.DB, ids []int64) (map[int64]*assignment, error) {
	result := map[int64]*assignment{}
	if len(ids) == 0 {
		return result, nil
	}
	for _, id := range ids {
		result[id] = &assignment{RoleIDs: []int64{}, PositionIDs: []int64{}}
	}
	var members []access.Member
	var positions []access.PositionAssignment
	var subjects []struct {
		UserID   int64
		Limits   string
		Archived bool
	}
	if e := tx.Where("user_id IN ?", ids).Order("role_id").Find(&members).Error; e != nil {
		return nil, e
	}
	if e := tx.Where("user_id IN ?", ids).Order("position_id").Find(&positions).Error; e != nil {
		return nil, e
	}
	if e := tx.Table("access_subjects").Select("user_id,limits,archived_at IS NOT NULL AS archived").Where("user_id IN ?", ids).Scan(&subjects).Error; e != nil {
		return nil, e
	}
	for _, m := range members {
		a := result[m.UserID]
		a.RoleIDs = append(a.RoleIDs, m.RoleID)
	}
	for _, m := range positions {
		a := result[m.UserID]
		a.PositionIDs = append(a.PositionIDs, m.PositionID)
	}
	for _, s := range subjects {
		a := result[s.UserID]
		a.Archived = s.Archived
		if e := json.Unmarshal([]byte(s.Limits), &a.Limits); e != nil {
			return nil, e
		}
	}
	return result, nil
}
func (r *request) checkAssignments(tx *gorm.DB, old *store.User, v *core.Actor, p *assignment, password bool) error {
	create := old == nil
	if !r.Actor.Admin() && v.Dept != r.Actor.Dept {
		return core.Denied
	}
	var d department
	if err := tx.Where("dept_key=?", v.Dept).First(&d).Error; err != nil {
		if err != gorm.ErrRecordNotFound || !r.Actor.Admin() || p.RoleIDs != nil {
			return core.Bad("请选择已登记的部门")
		}
		// Compatibility for 1.0 clients that submit only the original role and dept.
		d = department{DeptKey: v.Dept, Name: v.Dept, Active: true, Revision: 1}
		if e := tx.Create(&d).Error; e != nil {
			return e
		}
	} else if !d.Active {
		return core.Bad("部门已停用")
	}
	legacy := p.RoleIDs == nil
	if legacy {
		var role access.Role
		if err := tx.Where("builtin AND code=?", v.Role).First(&role).Error; err != nil {
			return core.Bad("请选择角色")
		}
		p.RoleIDs = []int64{role.ID}
	}
	if len(p.RoleIDs) < 1 || len(p.RoleIDs) > 32 || !unique(p.RoleIDs) || len(p.PositionIDs) > 32 || !unique(p.PositionIDs) {
		return core.Bad("请分配 1 至 32 个不同的角色，岗位不可重复")
	}
	slices.Sort(p.RoleIDs)
	slices.Sort(p.PositionIDs)
	var roles []access.Role
	if e := tx.Where("id IN ?", p.RoleIDs).Find(&roles).Error; e != nil {
		return e
	}
	if len(roles) != len(p.RoleIDs) {
		return core.Bad("角色不存在")
	}
	v.Role = "member"
	for _, role := range roles {
		grant, e := role.Grant()
		if e != nil {
			return e
		}
		if !delegable(r.Actor, grant) {
			return core.Denied
		}
		if role.Builtin && (role.Code == "admin" || role.Code == "manager" && v.Role != "admin") {
			v.Role = role.Code
		}
	}
	if v.Role == "admin" && (len(roles) != 1 || p.Limits.Selected || p.Limits.Documents != nil || p.Limits.Agents != nil) {
		return core.Bad("平台管理员需单独分配，不适用个人限制")
	}
	if len(p.PositionIDs) > 0 {
		var n int64
		if e := tx.Model(&position{}).Where("id IN ? AND active", p.PositionIDs).Count(&n).Error; e != nil {
			return e
		}
		if int(n) != len(p.PositionIDs) {
			return core.Bad("岗位不存在或已停用")
		}
	}
	if err := validateLimits(tx, p.Limits); err != nil {
		return err
	}
	var prev assignment
	if !create {
		items, e := readAssignments(tx, []int64{old.ID})
		if e != nil {
			return e
		}
		prev = *items[old.ID]
		if prev.Archived {
			return core.Bad("请先恢复已归档账号")
		}
		if legacy && (len(prev.PositionIDs) > 0 || !reflect.DeepEqual(prev.Limits, core.Limits{}) || !singleBuiltin(tx, prev.RoleIDs, old.Role)) {
			return core.Conflict
		}
		if !r.Actor.Admin() {
			if old.Role == "admin" || old.Dept != r.Actor.Dept {
				return core.Denied
			}
			var existing []access.Role
			if e = tx.Where("id IN ?", prev.RoleIDs).Find(&existing).Error; e != nil {
				return e
			}
			for _, item := range existing {
				g, e := item.Grant()
				if e != nil || !delegable(r.Actor, g) {
					return core.Denied
				}
			}
		}
		if (old.Name != v.Name || !slices.Equal(prev.PositionIDs, p.PositionIDs)) && !r.Actor.Can("system:user:update") {
			return core.Denied
		}
		if old.Active != v.Active && !r.Actor.Can("system:user:status") || password && !r.Actor.Can("system:user:reset") {
			return core.Denied
		}
	}
	if (create || old.Dept != v.Dept || !slices.Equal(prev.RoleIDs, p.RoleIDs) || !reflect.DeepEqual(prev.Limits, p.Limits)) && !r.Actor.Can("system:user:grant") {
		return core.Denied
	}
	for _, role := range roles {
		if !role.Active && !slices.Contains(prev.RoleIDs, role.ID) {
			return core.Bad("不能分配已停用角色")
		}
	}
	return nil
}
func singleBuiltin(tx *gorm.DB, ids []int64, code string) bool {
	var n int64
	return len(ids) == 1 && tx.Model(&access.Role{}).Where("id=? AND builtin AND code=?", ids[0], code).Count(&n).Error == nil && n == 1
}
func persistAssignments(tx *gorm.DB, userID int64, p assignment) error {
	if e := tx.Where("user_id=?", userID).Delete(&access.Member{}).Error; e != nil {
		return e
	}
	if e := tx.Where("user_id=?", userID).Delete(&access.PositionAssignment{}).Error; e != nil {
		return e
	}
	for _, id := range p.RoleIDs {
		if e := tx.Create(&access.Member{UserID: userID, RoleID: id}).Error; e != nil {
			return e
		}
	}
	for _, id := range p.PositionIDs {
		if e := tx.Create(&access.PositionAssignment{UserID: userID, PositionID: id}).Error; e != nil {
			return e
		}
	}
	return tx.Exec("INSERT INTO access_subjects(user_id,limits) VALUES (?,?::jsonb) ON CONFLICT(user_id) DO UPDATE SET limits=excluded.limits", userID, core.JSON(p.Limits)).Error
}
func (a *App) archive(r *request) (any, error) {
	var p struct {
		revisionBody
		Restore bool `json:"restore"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if r.Actor.ID == r.ID() {
		return nil, core.Denied
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		var u store.User
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, r.ID()).Error; e != nil {
			return e
		}
		if u.Revision != p.Revision {
			return core.Conflict
		}
		if u.Role == "admin" || a.Cfg.Demo && slices.Contains([]string{"chen", "zhou", "lin"}, u.Login) || !r.Actor.Admin() && (r.Actor.Dept != u.Dept || u.Role != "member") {
			return core.Denied
		}
		if !r.Actor.Admin() {
			var n int64
			if e := tx.Raw("SELECT count(*) FROM access_members m JOIN access_roles a ON a.id=m.role_id WHERE m.user_id=? AND a.code!='member'", u.ID).Scan(&n).Error; e != nil {
				return e
			}
			if n > 0 {
				return core.Denied
			}
		}
		previous, err := readState(tx, u.Actor)
		if err != nil {
			return err
		}
		if previous.Archived != p.Restore {
			return core.Conflict
		}
		if e := tx.Exec("UPDATE users SET active=false,revision=revision+1,updated_at=now() WHERE id=?", u.ID).Error; e != nil {
			return e
		}
		if e := tx.Where("user_id=?", u.ID).Delete(&store.Session{}).Error; e != nil {
			return e
		}
		if e := tx.Exec("INSERT INTO access_subjects(user_id,archived_at) VALUES (?,CASE WHEN ? THEN NULL ELSE now() END) ON CONFLICT(user_id) DO UPDATE SET archived_at=excluded.archived_at", u.ID, p.Restore).Error; e != nil {
			return e
		}
		now := *previous.assignment
		now.Archived = !p.Restore
		u.Active = false
		return r.auditAccess(tx, "user.archive", fmt.Sprintf("%s · 恢复=%t", u.Login, p.Restore), previous, userState(u.Actor, &now))
	})
}
