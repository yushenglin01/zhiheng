package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/casbin/casbin/v3"
	"github.com/casbin/casbin/v3/model"
	"gorm.io/gorm"
	"zhiheng/internal/core"
)

type Role struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Code     string `json:"code"`
	Note     string `json:"note"`
	Builtin  bool   `json:"builtin"`
	Active   bool   `json:"active"`
	Policy   string `json:"-"`
	Revision int64  `json:"revision"`
}

func (Role) TableName() string { return "access_roles" }
func (r Role) Grant() (core.Grant, error) {
	if r.Builtin {
		return Builtin(r.Code), nil
	}
	var g core.Grant
	err := json.Unmarshal([]byte(r.Policy), &g)
	g.Code = r.Code
	return g, err
}

type Member struct{ UserID, RoleID int64 }

func (Member) TableName() string { return "access_members" }

type PositionAssignment struct{ UserID, PositionID int64 }

func (PositionAssignment) TableName() string { return "org_assignments" }

// The cache is only for compiled immutable models. Membership, status, grants
// and subject limits come from PostgreSQL on every request and worker job.
const policyModel = `[request_definition]
r = sub, obj
[policy_definition]
p = sub, obj
[role_definition]
g = _, _
[policy_effect]
e = some(where (p.eft == allow))
[matchers]
m = r.obj == p.obj && g(r.sub, p.sub)`

var compiled = struct {
	sync.Mutex
	models map[string]*casbin.Enforcer
}{models: map[string]*casbin.Enforcer{}}

func engine(grants []core.Grant) (*casbin.Enforcer, error) {
	var b strings.Builder
	for _, g := range grants {
		fmt.Fprintf(&b, "%s=%s;", g.Code, strings.Join(g.Codes, ","))
	}
	key := b.String()
	compiled.Lock()
	defer compiled.Unlock()
	if en := compiled.models[key]; en != nil {
		return en, nil
	}
	m, e := model.NewModelFromString(policyModel)
	if e != nil {
		return nil, e
	}
	en, e := casbin.NewEnforcer(m)
	if e != nil {
		return nil, e
	}
	for _, g := range grants {
		role := "role/" + g.Code
		if _, e = en.AddGroupingPolicy("subject", role); e != nil {
			return nil, e
		}
		for _, code := range g.Codes {
			if _, e = en.AddPolicy(role, code); e != nil {
				return nil, e
			}
		}
	}
	if len(compiled.models) >= 256 {
		clear(compiled.models)
	}
	compiled.models[key] = en
	return en, nil
}
func Compile(grants []core.Grant, limit core.Limits) (*core.Authorization, error) {
	for _, g := range grants {
		if e := ValidateCodes(g.Codes); e != nil {
			return nil, e
		}
	}
	en, e := engine(grants)
	if e != nil {
		return nil, e
	}
	ans := &core.Authorization{Limits: limit, Grants: grants, Codes: []string{}}
	ans.Check = func(code string) bool {
		ok, err := en.Enforce("subject", code)
		return err == nil && ok
	}
	for _, g := range grants {
		for _, code := range g.Codes {
			if !slices.Contains(ans.Codes, code) {
				ans.Codes = append(ans.Codes, code)
			}
		}
	}
	slices.Sort(ans.Codes)
	return ans, nil
}
func Resolve(db *gorm.DB, u *core.Actor) error {
	u.Access = nil
	if !u.Active || u.MustChange {
		return core.Denied
	}
	var rows []struct {
		Role
		Limits string
	}
	err := db.Table("access_roles r").Select("r.*,coalesce(s.limits::text,'{}') AS limits").
		Joins("JOIN access_members m ON m.role_id=r.id").
		Joins("JOIN users u ON u.id=m.user_id").
		Joins("JOIN org_departments d ON d.dept_key=u.dept AND d.active").
		Joins("LEFT JOIN access_subjects s ON s.user_id=u.id").
		Where("u.id=? AND u.active AND NOT u.must_change AND u.revision=? AND r.active AND s.archived_at IS NULL", u.ID, u.Revision).
		Order("r.id").Scan(&rows).Error
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return core.Denied
	}
	var limits core.Limits
	if err = json.Unmarshal([]byte(rows[0].Limits), &limits); err != nil {
		return err
	}
	var grants []core.Grant
	var tree []string
	admin := false
	for _, r := range rows {
		g, e := r.Grant()
		if e != nil {
			return e
		}
		if r.Builtin && g.Code == "admin" {
			admin = true
		}
		if g.Scope == "tree" {
			if tree == nil {
				if e = db.Raw(`WITH RECURSIVE subtree AS (
    SELECT id,dept_key FROM org_departments WHERE active AND dept_key=?
    UNION SELECT d.id,d.dept_key FROM org_departments d JOIN subtree s ON d.parent_id=s.id WHERE d.active)
    SELECT dept_key FROM subtree ORDER BY id`, u.Dept).Scan(&tree).Error; e != nil {
					return e
				}
			}
			g.Departments = tree
		}
		grants = append(grants, g)
	}
	if admin != u.Admin() {
		return errors.New("administrator grant mismatch")
	}
	if u.SpaceID != 0 {
		grants, err = SpaceGrants(*u, grants)
		if err != nil {
			return err
		}
	}
	u.Access, err = Compile(grants, limits)
	return err
}
