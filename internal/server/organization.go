package server

import (
	"fmt"
	"gorm.io/gorm"
	"regexp"
	"zhiheng/internal/core"
)

type department struct {
	ID       int64  `json:"id"`
	ParentID *int64 `json:"parentId"`
	DeptKey  string `json:"key"`
	Name     string `json:"name"`
	Active   bool   `json:"active"`
	Sort     int    `json:"sort"`
	Revision int64  `json:"revision"`
	Count    int    `json:"count" gorm:"->"`
}

func (department) TableName() string { return "org_departments" }

type position struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Active   bool   `json:"active"`
	Sort     int    `json:"sort"`
	Revision int64  `json:"revision"`
	Count    int    `json:"count" gorm:"->"`
}

func (position) TableName() string { return "org_positions" }

var identifier = regexp.MustCompile("^[a-z][a-z0-9_-]{1,47}$")

func (a *App) departments(r *request) (any, error) {
	list := []department{}
	err := r.DB.Select("org_departments.*, (SELECT count(*) FROM users u WHERE u.dept=dept_key) AS count").Order("sort,id").Find(&list).Error
	return list, err
}
func (a *App) positions(r *request) (any, error) {
	list := []position{}
	err := r.DB.Select("org_positions.*, (SELECT count(*) FROM org_assignments p WHERE p.position_id=org_positions.id) AS count").Order("sort,id").Find(&list).Error
	return list, err
}
func departmentFree(tx *gorm.DB, d department) error {
	var count int64
	e := tx.Raw(`SELECT (SELECT count(*) FROM users WHERE dept=?)
 + (SELECT count(*) FROM org_departments WHERE parent_id=?)
 + (SELECT count(*) FROM access_roles WHERE policy->'departments' @> jsonb_build_array(?::text))
 + (SELECT count(*) FROM documents WHERE dept=?)`, d.DeptKey, d.ID, d.DeptKey, d.DeptKey).Scan(&count).Error
	if e != nil {
		return e
	}
	if count != 0 {
		return core.Bad("部门仍有关联的成员、子部门、角色范围或文档")
	}
	return nil
}
func invalidateTrees(tx *gorm.DB) error {
	return invalidateUsers(tx, tx.Table("access_members m").Select("m.user_id").Joins("JOIN access_roles r ON r.id=m.role_id").Where("r.active AND r.policy->>'scope'='tree'"))
}
func (a *App) saveDepartment(r *request) (any, error) {
	var d department
	if err := r.BindJSON(&d); err != nil {
		return nil, err
	}
	if !core.Text(d.DeptKey, 48) || d.DeptKey == "*" || !core.Text(d.Name, 48) || d.Sort < 0 || d.Sort > 9999 {
		return nil, core.Bad("请检查部门名称、数据匹配值和顺序")
	}
	create := r.Request.Method == "POST"
	err := r.manage(func(tx *gorm.DB) error {
		var old department
		if create {
			d.ID = 0
			d.Revision = 1
		} else {
			if e := tx.First(&old, r.ID()).Error; e != nil {
				return e
			}
			if old.Revision != d.Revision {
				return core.Conflict
			}
			if old.DeptKey != d.DeptKey {
				return core.Bad("部门的数据匹配值不可修改")
			}
			if !d.Active && old.Active {
				if e := departmentFree(tx, old); e != nil {
					return e
				}
			}
			d.ID = old.ID
			d.Revision++
		}
		// Attaching an arbitrary department key to a subtree can silently
		// add historical rows to a tree grant, even if the department is empty.
		if !r.Actor.Admin() && (idValue(old.ParentID) != idValue(d.ParentID) || !create && old.Active != d.Active && d.ParentID != nil) {
			return core.Fail(403, "调整部门层级会改变数据范围，需要平台管理员操作")
		}
		parent := d.ParentID
		for depth := 1; parent != nil; depth++ {
			if *parent == d.ID || depth >= 32 || *parent < 1 {
				return core.Bad("部门层级循环或过深")
			}
			var ancestor department
			if e := tx.First(&ancestor, *parent).Error; e != nil || !ancestor.Active {
				return core.Bad("请选择启用中的上级部门")
			}
			parent = ancestor.ParentID
		}
		if e := tx.Save(&d).Error; e != nil {
			return e
		}
		if idValue(old.ParentID) != idValue(d.ParentID) || old.Active != d.Active {
			if e := invalidateTrees(tx); e != nil {
				return e
			}
		}
		return r.Audit(tx, "department.save", fmt.Sprintf("%s · %s · 上级 %d → %d", d.Name, d.DeptKey, idValue(old.ParentID), idValue(d.ParentID)))
	})
	return d, err
}
func idValue(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
func (a *App) deleteDepartment(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		var d department
		if e := tx.First(&d, r.ID()).Error; e != nil {
			return e
		}
		if rev != d.Revision {
			return core.Conflict
		}
		if e := departmentFree(tx, d); e != nil {
			return e
		}
		if e := tx.Delete(&d).Error; e != nil {
			return e
		}
		if d.ParentID != nil {
			if e := invalidateTrees(tx); e != nil {
				return e
			}
		}
		return r.Audit(tx, "department.delete", d.DeptKey)
	})
}
func positionFree(tx *gorm.DB, id int64) error {
	var n int64
	if e := tx.Table("org_assignments").Where("position_id=?", id).Count(&n).Error; e != nil {
		return e
	}
	if n > 0 {
		return core.Bad("请先解除该岗位的成员关联")
	}
	return nil
}
func (a *App) savePosition(r *request) (any, error) {
	var p position
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if !identifier.MatchString(p.Code) || !core.Text(p.Name, 48) || p.Sort < 0 || p.Sort > 9999 {
		return nil, core.Bad("请输入岗位名称和 2 至 48 位小写字母开头的编码，支持数字及横线、下划线")
	}
	err := r.manage(func(tx *gorm.DB) error {
		if r.Request.Method == "POST" {
			p.ID = 0
			p.Revision = 1
		} else {
			var old position
			if e := tx.First(&old, r.ID()).Error; e != nil {
				return e
			}
			if old.Revision != p.Revision {
				return core.Conflict
			}
			if old.Code != p.Code {
				return core.Bad("岗位编码不可更改")
			}
			if !p.Active && old.Active {
				if e := positionFree(tx, old.ID); e != nil {
					return e
				}
			}
			p.ID = old.ID
			p.Revision++
		}
		if e := tx.Save(&p).Error; e != nil {
			return e
		}
		return r.Audit(tx, "position.save", p.Name+" · "+p.Code)
	})
	return p, err
}
func (a *App) deletePosition(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		var p position
		if e := tx.First(&p, r.ID()).Error; e != nil {
			return e
		}
		if rev != p.Revision {
			return core.Conflict
		}
		if e := positionFree(tx, p.ID); e != nil {
			return e
		}
		if e := tx.Delete(&p).Error; e != nil {
			return e
		}
		return r.Audit(tx, "position.delete", p.Code)
	})
}
