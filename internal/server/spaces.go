package server

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type space struct {
	RetiredAt   *time.Time `json:"retiredAt,omitempty"`
	ID          int64      `json:"id" gorm:"primaryKey;autoIncrement:false"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	OwnerID     int64      `json:"ownerId"`
	Enabled     bool       `json:"enabled"`
	Revision    int64      `json:"revision"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

func (space) TableName() string { return "workspaces" }

type seat struct {
	SpaceID int64   `json:"-" gorm:"primaryKey;autoIncrement:false"`
	UserID  int64   `json:"userId" gorm:"primaryKey;autoIncrement:false"`
	Seat    string  `json:"seat"`
	RoleIDs []int64 `json:"roleIds" gorm:"serializer:json;type:jsonb"`
	Enabled bool    `json:"enabled"`
}

func (seat) TableName() string { return "workspace_members" }
func (a *App) workspaceRoutes(api *gin.RouterGroup) {
	g := api.Group("/workspaces")
	g.GET("", a.wrap("session", a.listSpaces))
	g.POST("", a.wrap("session", a.createSpace))
	g.GET("/:id/retirement", a.wrap("session", a.spaceRetirement))
	g.DELETE("/:id", a.wrap("session", a.retireSpace(false)))
	g.POST("/:id/recover", a.wrap("session", a.retireSpace(true)))
	g.GET("/:id", a.wrap("session", a.spaceMembers))
	g.PUT("/:id", a.wrap("session", a.renameSpace))
	g.POST("/:id/seat", a.wrap("session", a.grantSeat))
	g.POST("/:id/transfer", a.wrap("session", a.transferSpace))
	g.POST("/:id/status", a.wrap("session", a.spaceStatus))
}
func spaceIdentity(r *request) error {
	if r.Actor.SpaceID != 0 || r.Actor.MustChange {
		return core.Denied
	}
	return access.Resolve(r.DB, &r.Actor)
}
func (a *App) listSpaces(r *request) (any, error) {
	if err := spaceIdentity(r); err != nil {
		return nil, err
	}
	type view struct {
		space
		Seat   string `json:"seat"`
		Member bool   `json:"member"`
	}
	// Use an explicit projection for the embedded space columns.
	var spaces []space
	q := r.DB.Order("id")
	var reserved int64
	if r.Actor.Admin() {
		if e := r.DB.Model(&space{}).Where("retired_at IS NOT NULL").Count(&reserved).Error; e != nil {
			return nil, e
		}
	}
	if r.Query("retired") == "1" {
		q = q.Where("retired_at IS NOT NULL AND owner_id=?", r.Actor.ID)
	} else {
		q = q.Where("retired_at IS NULL")
	}
	if !r.Actor.Admin() {
		q = q.Where("id IN (SELECT space_id FROM workspace_members WHERE user_id=? AND enabled)", r.Actor.ID)
	}
	if e := q.Find(&spaces).Error; e != nil {
		return nil, e
	}
	var seats []seat
	if e := r.DB.Where("user_id=? AND enabled", r.Actor.ID).Find(&seats).Error; e != nil {
		return nil, e
	}
	out := []view{}
	for _, s := range spaces {
		item := view{space: s}
		for _, m := range seats {
			if m.SpaceID == s.ID {
				item.Seat = m.Seat
				item.Member = true
			}
		}
		if item.Member || r.Actor.Admin() {
			out = append(out, item)
		}
	}
	return obj{"items": out, "canCreate": r.Actor.Admin(), "reserved": reserved, "capacity": store.SpaceSlots}, store.Fresh(r.DB, r.Actor)
}

type spaceForm struct {
	Revision    int64  `json:"revision"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (p spaceForm) valid() bool {
	return core.Text(p.Name, 48) && (p.Description == "" || core.Text(p.Description, 200)) && p.Name != "默认空间"
}
func (a *App) createSpace(r *request) (any, error) {
	if e := spaceIdentity(r); e != nil || !r.Actor.Admin() {
		return nil, core.Denied
	}
	var p spaceForm
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if !p.valid() || p.Revision != 0 {
		return nil, core.Bad("请填写有效且唯一的空间名称")
	}
	v := space{Name: p.Name, Description: p.Description, OwnerID: r.Actor.ID, Revision: 1, Enabled: true}
	e := r.manage(func(tx *gorm.DB) error {
		var assigned []int64
		if e := tx.Model(&space{}).Pluck("id", &assigned).Error; e != nil {
			return e
		}
		if len(assigned) >= store.SpaceSlots {
			return core.Conflict
		}
		for n := int64(1); n <= store.SpaceSlots; n++ {
			if !slices.Contains(assigned, n) && store.PreparedSpace(tx, n) {
				v.ID = n
				break
			}
		}
		if v.ID == 0 {
			return core.Fail(503, "尚未初始化工作空间，请按本版部署说明准备独立数据库命名空间")
		}
		if err := tx.Create(&v).Error; err != nil {
			return err
		}
		owner := seat{SpaceID: v.ID, UserID: r.Actor.ID, Seat: "owner", RoleIDs: []int64{}, Enabled: true}
		if err := tx.Create(&owner).Error; err != nil {
			return err
		}
		if err := store.InitSpace(tx, v.ID); err != nil {
			return err
		}
		if err := syncSeat(tx, r.Actor, owner); err != nil {
			return err
		}
		if err := r.Audit(tx, "workspace.create", fmt.Sprint(v.ID)); err != nil {
			return err
		}
		if err := store.UseDefault(tx); err != nil {
			return err
		}
		return r.Audit(tx, "workspace.create", fmt.Sprint(v.ID))
	})
	return v, e
}
func managedSpace(tx *gorm.DB, r *request, rev int64, owner, lock bool) (space, error) {
	var v space
	q := tx
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := q.First(&v, r.ID()).Error; e != nil {
		return v, e
	}
	if v.RetiredAt != nil {
		return v, core.Missing
	}
	if lock && v.Revision != rev {
		return v, core.Conflict
	}
	if r.Actor.Admin() {
		return v, nil
	}
	var m seat
	if e := tx.Where("space_id=? AND user_id=? AND enabled", v.ID, r.Actor.ID).First(&m).Error; e != nil {
		return v, core.Denied
	}
	if (v.OwnerID != r.Actor.ID || m.Seat != "owner") && (owner || m.Seat != "admin" || !v.Enabled) {
		return v, core.Denied
	}
	return v, nil
}
func (a *App) spaceMembers(r *request) (any, error) {
	if e := spaceIdentity(r); e != nil {
		return nil, e
	}
	v, e := managedSpace(r.DB, r, 0, false, false)
	if e != nil {
		return nil, e
	}
	var seats []seat
	if e := r.DB.Where("space_id=? AND enabled", v.ID).Order("user_id").Find(&seats).Error; e != nil {
		return nil, e
	}
	var people []store.User
	if e := r.DB.Select("id,name,login,dept,active").Where("id IN (SELECT user_id FROM workspace_members WHERE space_id=? AND enabled)", v.ID).Find(&people).Error; e != nil {
		return nil, e
	}
	out := []obj{}
	for _, m := range seats {
		for _, u := range people {
			if m.UserID == u.ID {
				out = append(out, obj{"userId": u.ID, "name": u.Name, "login": u.Login, "department": u.Dept, "active": u.Active, "seat": m.Seat, "roleIds": m.RoleIDs})
			}
		}
	}
	roles := []access.Role{}
	if e := r.DB.Table(store.SpaceSchema(v.ID) + ".access_roles").Where("active AND NOT builtin").Order("id").Find(&roles).Error; e != nil {
		return nil, e
	}
	return obj{"space": v, "items": out, "roles": roles, "owner": r.Actor.Admin() || v.OwnerID == r.Actor.ID}, store.Fresh(r.DB, r.Actor)
}

// syncSeat runs only after a transaction-local search_path switch. New seats
// use local role grants and an unusable credential. Existing passwords and
// sessions never leave the control schema.
func syncSeat(tx *gorm.DB, person core.Actor, m seat) error {
	role := "member"
	if m.Seat == "owner" || m.Seat == "admin" {
		role = "admin"
	}
	var grants []access.Role
	q := tx.Where("active")
	if m.Seat == "custom" {
		if len(m.RoleIDs) == 0 || len(m.RoleIDs) > 16 {
			return core.Bad("请分配当前空间的自定义角色")
		}
		if e := q.Where("NOT builtin AND id IN ?", m.RoleIDs).Find(&grants).Error; e != nil {
			return e
		}
		if len(m.RoleIDs) != len(grants) {
			return core.Bad("角色不存在、重复或已停用")
		}
		for _, row := range grants {
			g, e := row.Grant()
			if e != nil {
				return e
			}
			if g.Clearance == "manager" {
				role = "manager"
			}
		}
	} else {
		if len(m.RoleIDs) != 0 {
			return core.Bad("预置身份不能附加其他角色")
		}
		if e := q.Where("builtin AND code=?", role).Find(&grants).Error; e != nil {
			return e
		}
		if len(grants) != 1 {
			return core.Conflict
		}
	}
	if e := tx.Exec(`INSERT INTO org_departments(dept_key,name) VALUES(?,?) ON CONFLICT(dept_key) DO NOTHING`, person.Dept, person.Dept).Error; e != nil {
		return e
	}
	if e := tx.Exec(`INSERT INTO users(id,login,name,role,dept,active,must_change,space_id,space_role,password) VALUES(?,?,?,?,?,?,?,?,?,'!')
 ON CONFLICT(id) DO UPDATE SET login=excluded.login,name=excluded.name,role=excluded.role,dept=excluded.dept,active=excluded.active,
 must_change=excluded.must_change,space_role=excluded.space_role,revision=users.revision+1,updated_at=now()`,
		person.ID, person.Login, person.Name, role, person.Dept, person.Active && m.Enabled, person.MustChange, m.SpaceID, m.Seat).Error; e != nil {
		return e
	}
	if e := tx.Where("user_id=?", m.UserID).Delete(&access.Member{}).Error; e != nil {
		return e
	}
	for _, grant := range grants {
		if e := tx.Create(&access.Member{UserID: m.UserID, RoleID: grant.ID}).Error; e != nil {
			return e
		}
	}
	return nil
}
func saveSpace(tx *gorm.DB, r *request, v *space, action string) error {
	v.Revision++
	if e := tx.Save(v).Error; e != nil {
		return e
	}
	return r.Audit(tx, "workspace."+action, fmt.Sprint(v.ID))
}
func (a *App) renameSpace(r *request) (any, error) {
	if e := spaceIdentity(r); e != nil {
		return nil, e
	}
	var p spaceForm
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !p.valid() {
		return nil, core.Bad("请填写有效的空间名称和描述")
	}
	var out space
	e := r.manage(func(tx *gorm.DB) error {
		v, err := managedSpace(tx, r, p.Revision, false, true)
		if err != nil {
			return err
		}
		v.Name = p.Name
		v.Description = p.Description
		out = v
		return saveSpace(tx, r, &out, "rename")
	})
	return out, e
}

type seatRequest struct {
	Revision int64   `json:"revision"`
	Login    string  `json:"login"`
	Seat     string  `json:"seat"`
	RoleIDs  []int64 `json:"roleIds"`
}

func (a *App) grantSeat(r *request) (any, error) {
	if e := spaceIdentity(r); e != nil {
		return nil, e
	}
	var p seatRequest
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Login, 48) || !slices.Contains([]string{"admin", "member", "viewer", "custom", "remove"}, p.Seat) {
		return nil, core.Bad("请检查成员账号与身份")
	}
	var v space
	err := r.manage(func(tx *gorm.DB) error {
		var e error
		v, e = managedSpace(tx, r, p.Revision, false, true)
		if e != nil {
			return e
		}
		if !v.Enabled {
			return core.Conflict
		}
		var person store.User
		if e = tx.Omit("Password").Clauses(clause.Locking{Strength: "SHARE"}).First(&person, "login=?", strings.ToLower(p.Login)).Error; e != nil {
			return e
		}
		if person.ID == v.OwnerID || person.ID == r.Actor.ID || !person.Active && p.Seat != "remove" {
			return core.Denied
		}
		m := seat{}
		e = tx.Where("space_id=? AND user_id=?", v.ID, person.ID).First(&m).Error
		if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		if !r.Actor.Admin() && r.Actor.ID != v.OwnerID && (m.Seat == "admin" || m.Seat == "custom" || p.Seat == "custom" || p.Seat == "admin") {
			return core.Denied
		}
		m.SpaceID = v.ID
		m.UserID = person.ID
		if p.Seat == "remove" {
			if !m.Enabled {
				return core.Missing
			}
			m.Enabled = false
		} else {
			m.Enabled = true
			m.Seat = p.Seat
			m.RoleIDs = append([]int64{}, p.RoleIDs...)
		}
		if e = tx.Save(&m).Error; e != nil {
			return e
		}
		if e = store.UseSpace(tx, v.ID); e != nil {
			return e
		}
		if m.Enabled {
			e = syncSeat(tx, person.Actor, m)
		} else {
			e = tx.Exec("UPDATE users SET active=false,revision=revision+1,updated_at=now() WHERE id=?", person.ID).Error
		}
		if e != nil {
			return e
		}
		if e = r.Audit(tx, "workspace."+p.Seat, fmt.Sprint(person.ID)); e != nil {
			return e
		}
		if e = store.UseDefault(tx); e != nil {
			return e
		}
		return saveSpace(tx, r, &v, fmt.Sprintf("member.%s.%d", p.Seat, person.ID))
	})
	return v, err
}

func (a *App) transferSpace(r *request) (any, error) {
	if e := spaceIdentity(r); e != nil {
		return nil, e
	}
	var p struct {
		Revision int64 `json:"revision"`
		UserID   int64 `json:"userId"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var v space
	err := r.manage(func(tx *gorm.DB) error {
		var e error
		v, e = managedSpace(tx, r, p.Revision, true, true)
		if e != nil {
			return e
		}
		if !v.Enabled || p.UserID == v.OwnerID || p.UserID < 1 {
			return core.Conflict
		}
		old := v.OwnerID
		if e = tx.Model(&seat{}).Where("space_id=? AND user_id=?", v.ID, old).Update("seat", "admin").Error; e != nil {
			return e
		}
		res := tx.Model(&seat{}).Where("space_id=? AND user_id=? AND enabled AND user_id IN (SELECT id FROM users WHERE active AND NOT must_change)", v.ID, p.UserID).Updates(obj{"seat": "owner", "role_ids": gorm.Expr("'[]'::jsonb")})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Denied
		}
		if e = store.UseSpace(tx, v.ID); e != nil {
			return e
		}
		if e = tx.Exec("UPDATE users SET space_role='admin',revision=revision+1 WHERE id=?", old).Error; e != nil {
			return e
		}
		if e = tx.Exec("UPDATE users SET space_role='owner',role='admin',revision=revision+1 WHERE id=?", p.UserID).Error; e != nil {
			return e
		}
		if e = tx.Exec("DELETE FROM access_members WHERE user_id=?", p.UserID).Error; e != nil {
			return e
		}
		if e = tx.Exec("INSERT INTO access_members(user_id,role_id) SELECT ?,id FROM access_roles WHERE code='admin' AND builtin", p.UserID).Error; e != nil {
			return e
		}
		if e = r.Audit(tx, "workspace.transfer", fmt.Sprint(p.UserID)); e != nil {
			return e
		}
		if e = store.UseDefault(tx); e != nil {
			return e
		}
		v.OwnerID = p.UserID
		return saveSpace(tx, r, &v, "transfer")
	})
	return v, err
}
func (a *App) spaceStatus(r *request) (any, error) {
	if e := spaceIdentity(r); e != nil {
		return nil, e
	}
	var p struct {
		Revision int64 `json:"revision"`
		Enabled  *bool `json:"enabled"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.Enabled == nil {
		return nil, core.Bad("请指定启停状态")
	}
	var v space
	err := r.manage(func(tx *gorm.DB) error {
		var e error
		v, e = managedSpace(tx, r, p.Revision, true, true)
		if e != nil {
			return e
		}
		if v.Enabled == *p.Enabled {
			return core.Conflict
		}
		v.Enabled = *p.Enabled
		if e = store.UseSpace(tx, v.ID); e != nil {
			return e
		}
		if e = tx.Exec(`UPDATE users u SET active=(? AND acc.active AND m.enabled), revision=u.revision+1, updated_at=now()
    FROM public.workspace_members m JOIN public.users acc ON acc.id=m.user_id
    WHERE u.id=m.user_id AND m.space_id=?`, v.Enabled, v.ID).Error; e != nil {
			return e
		}
		if e = r.Audit(tx, "workspace.status", fmt.Sprint(v.Enabled)); e != nil {
			return e
		}
		if e = store.UseDefault(tx); e != nil {
			return e
		}
		return saveSpace(tx, r, &v, "status")
	})
	if err == nil && !v.Enabled {
		a.spaces.closeSpace(v.ID)
	}
	return v, err
}
