package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

const employeeFileCode = "ai:agent:workspace"

type employeeFile struct {
	ID        int64     `json:"id"`
	OwnerID   int64     `json:"-"`
	AgentID   int64     `json:"agentId"`
	Path      string    `json:"path"`
	Revision  int64     `json:"revision"`
	Body      string    `json:"body,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (employeeFile) TableName() string { return "ai_employee_files" }
func workPath(s string) bool {
	if !fs.ValidPath(s) || !core.Text(s, 240) || strings.Count(s, "/") > 7 || strings.ContainsAny(s, "\\:*?\"<>|") || !slices.Contains([]string{".md", ".txt", ".json", ".csv"}, strings.ToLower(path.Ext(s))) {
		return false
	}
	for _, p := range strings.Split(s, "/") {
		if !core.Text(p, 80) || strings.HasPrefix(p, ".") || strings.HasSuffix(p, ".") {
			return false
		}
	}
	return true
}
func deskAccess(db *gorm.DB, u core.Actor, id int64) error {
	if !agentAllowed(u, id, employeeFileCode) || !agentAllowed(u, id, "ai:agent:run") {
		return core.Denied
	}
	var n int64
	if e := db.Model(&assistant{}).Where("id=? AND active", id).Count(&n).Error; e != nil {
		return e
	}
	if n != 1 {
		return core.Denied
	}
	return store.Fresh(db, u)
}
func (a *App) employeeFiles(r *request) (any, error) {
	if e := deskAccess(r.DB, r.Actor, r.ID()); e != nil {
		return nil, e
	}
	list := []employeeFile{}
	e := r.DB.Omit("body").Where("owner_id=? AND agent_id=?", r.Actor.ID, r.ID()).Order("path").Find(&list).Error
	return list, e
}
func (a *App) employeeFileDetail(r *request) (any, error) {
	var f employeeFile
	if e := r.DB.Where("owner_id=?", r.Actor.ID).First(&f, r.ID()).Error; e != nil {
		return nil, e
	}
	if e := deskAccess(r.DB, r.Actor, f.AgentID); e != nil {
		return nil, e
	}
	return f, r.Audit(r.DB, "ai.employee.file.read", fmt.Sprintf("#%d · v%d", f.ID, f.Revision))
}
func (a *App) writeEmployeeFile(r *request) (any, error) {
	var p struct {
		Path     string `json:"path"`
		Body     string `json:"body"`
		Revision int64  `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	del, create := r.Request.Method == "DELETE", r.Request.Method == "POST"
	if !del && (!workPath(p.Path) || !utf8.ValidString(p.Body) || strings.ContainsRune(p.Body, 0) || len(p.Body) > 256<<10 || strings.EqualFold(path.Ext(p.Path), ".json") && !json.Valid([]byte(p.Body))) {
		return nil, core.Bad("请使用有效的相对路径和不超过 256 KiB 的 TXT、MD、CSV 或 JSON 正文")
	}
	var f employeeFile
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338118,?)", int32(r.Actor.ID)).Error; e != nil {
			return e
		}
		if create {
			f.AgentID = r.ID()
			f.OwnerID = r.Actor.ID
		} else if e := tx.Where("owner_id=?", r.Actor.ID).First(&f, r.ID()).Error; e != nil {
			return e
		}
		if e := deskAccess(tx, r.Actor, f.AgentID); e != nil {
			return e
		}
		if f.Revision != p.Revision {
			return core.Conflict
		}
		if del {
			if e := tx.Delete(&f).Error; e != nil {
				return e
			}
			f.Body = ""
			return r.Audit(tx, "ai.employee.file.delete", fmt.Sprint(f.ID))
		}
		var others []struct {
			Path string
			Size int
		}
		if e := tx.Model(&employeeFile{}).Select("path,octet_length(body) as size").Where("owner_id=? AND agent_id=? AND id<>?", f.OwnerID, f.AgentID, f.ID).Scan(&others).Error; e != nil {
			return e
		}
		total := len(p.Body)
		for _, v := range others {
			if v.Path == p.Path || strings.HasPrefix(v.Path, p.Path+"/") || strings.HasPrefix(p.Path, v.Path+"/") {
				return core.Conflict
			}
			total += v.Size
		}
		if len(others) >= 200 || total > 8<<20 {
			return core.Bad("每人每个员工最多 200 个文件、合计 8 MiB")
		}
		f.Path = p.Path
		f.Body = p.Body
		f.Revision++
		if e := tx.Save(&f).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.employee.file.save", fmt.Sprintf("#%d · v%d", f.ID, f.Revision))
	})
	return f, err
}
