package server

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type labProject struct {
	ID        int64             `json:"id"`
	OwnerID   int64             `json:"-"`
	Code      string            `json:"code"`
	Name      string            `json:"name"`
	Revision  int64             `json:"revision"`
	Files     map[string][]byte `json:"files" gorm:"serializer:json;type:jsonb"`
	Packages  map[string]string `json:"packages" gorm:"serializer:json;type:jsonb"`
	LastRun   int64             `json:"lastRun"`
	Archived  bool              `json:"-"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

func (labProject) TableName() string { return "ai_lab_projects" }
func (p labProject) key() string     { return fmt.Sprintf("%s@%d", p.Code, p.Revision) }

func validProjectFiles(files map[string][]byte) error {
	bad := core.Bad("请使用普通相对路径，最多 32 个文件，合计不超过 256 KiB，单个文件不超过 192 KiB")
	if files == nil || len(files) > 32 {
		return bad
	}
	total := 0
	used := map[string]bool{}
	dirs := map[string]bool{}
	for name, data := range files {
		total += len(data)
		key := strings.ToLower(name)
		if !config.LabPath(name) || used[key] || dirs[key] || data == nil || len(data) > 192<<10 || total > 256<<10 {
			return bad
		}
		used[key] = true
		for i, c := range key {
			if c == '/' {
				if used[key[:i]] {
					return bad
				}
				dirs[key[:i]] = true
			}
		}
	}
	return nil
}

func (a *App) projectRoutes(g *gin.RouterGroup) {
	g.GET("/lab", a.wrap("ai:tool:execute", a.labList))
	g.GET("/lab/projects/:id", a.wrap("ai:tool:project", a.getProject))
	g.POST("/lab/projects", a.wrap("ai:tool:project", a.changeProject))
	g.POST("/lab/forget", a.wrap("ai:tool:session", a.forgetSession))
}
func (a *App) labActive(r *request) bool {
	return a.spaceID == 0 && a.toolWorker != nil && r.Token == nil
}
func (a *App) labList(r *request) (any, error) {
	if !a.labActive(r) {
		return nil, core.Denied
	}
	projects := []obj{}
	scripts := []obj{}
	if r.Actor.Can("ai:tool:project") {
		var rows []labProject
		if err := r.DB.Where("owner_id=? AND NOT archived", r.Actor.ID).Order("updated_at DESC").Limit(25).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, p := range rows {
			names := []string{}
			for k := range p.Files {
				names = append(names, k)
			}
			slices.Sort(names)
			projects = append(projects, obj{"id": p.ID, "code": p.Code, "name": p.Name, "revision": p.Revision, "key": p.key(), "files": names, "packages": p.Packages, "lastRun": p.LastRun})
		}
	}
	if r.Actor.Can("ai:tool:package") {
		var rows []skill
		if e := r.DB.Where("kind='chat' AND active AND NOT archived AND bundle->'files' IS NOT NULL").Order("id DESC").Find(&rows).Error; e != nil {
			return nil, e
		}
		for _, s := range rows {
			for name, body := range s.Bundle.Files {
				if !scriptFile(name) || strings.TrimSpace(body) == "" {
					continue
				}
				scripts = append(scripts, obj{"key": fmt.Sprintf("%s@%d:%s", s.Code, s.Revision, name), "name": s.Name, "file": name, "source": body, "sha256": tokenHash(body)})
			}
		}
		slices.SortFunc(scripts, func(x, y obj) int { return strings.Compare(x["key"].(string), y["key"].(string)) })
	}
	return obj{"projects": projects, "scripts": scripts, "project": r.Actor.Can("ai:tool:project"), "session": r.Actor.Can("ai:tool:session"), "upload": r.Actor.Can("ai:tool:upload")}, nil
}
func (a *App) getProject(r *request) (any, error) {
	if !a.labActive(r) {
		return nil, core.Denied
	}
	var p labProject
	e := r.DB.Where("owner_id=? AND NOT archived", r.Actor.ID).First(&p, r.ID()).Error
	return p, e
}
func (a *App) changeProject(r *request) (any, error) {
	if !a.labActive(r) {
		return nil, core.Denied
	}
	var in struct {
		Code     string            `json:"code"`
		Name     string            `json:"name"`
		Revision int64             `json:"revision"`
		Files    map[string][]byte `json:"files"`
		Reset    bool              `json:"reset"`
		Remove   bool              `json:"remove"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if !config.LabName.MatchString(in.Code) || !core.Text(in.Name, 48) || in.Revision < 0 || in.Revision == 0 && in.Remove {
		return nil, core.Bad("项目请使用 2 到 32 位小写字母、数字、下划线或连字符，以字母开头")
	}
	if in.Remove {
		in.Files = map[string][]byte{}
		in.Reset = true
	}
	if e := validProjectFiles(in.Files); e != nil {
		return nil, e
	}
	p := labProject{OwnerID: r.Actor.ID, Code: in.Code, Packages: map[string]string{}}
	e := r.manage(func(tx *gorm.DB) error {
		if in.Revision == 0 {
			var count int64
			if e := tx.Model(&labProject{}).Where("owner_id=? AND NOT archived", r.Actor.ID).Count(&count).Error; e != nil {
				return e
			}
			if count >= 25 {
				return core.Bad("每人最多保留 25 个项目")
			}
			var dup int64
			if e := tx.Model(&labProject{}).Where("owner_id=? AND code=?", r.Actor.ID, in.Code).Count(&dup).Error; e != nil {
				return e
			}
			if dup != 0 {
				return core.Bad("项目编码已使用，请换一个编码")
			}
		} else if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=? AND code=? AND NOT archived", r.Actor.ID, in.Code).First(&p).Error; e != nil {
			return e
		}
		if in.Revision != p.Revision {
			return core.Conflict
		}
		p.Revision++
		p.Name = in.Name
		p.Files = in.Files
		p.LastRun = 0
		p.Archived = in.Remove
		if in.Reset {
			p.Packages = map[string]string{}
		}
		if e := tx.Save(&p).Error; e != nil {
			return e
		}
		action := "save"
		if in.Remove {
			action = "remove"
		}
		return r.Audit(tx, "ai.lab."+action, fmt.Sprintf("#%d v%d", p.ID, p.Revision))
	})
	return p, e
}

func (a *App) forgetSession(r *request) (any, error) {
	if !a.labActive(r) {
		return nil, core.Denied
	}
	var p struct {
		Profile string `json:"profile"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !config.LabName.MatchString(p.Profile) {
		return nil, core.Bad("请填写会话名称")
	}
	var ok bool
	if e := a.toolWorker.call(r.Ctx(), "session_forget", obj{"owner": fmt.Sprint(r.Actor.ID), "profile": p.Profile}, 8, &ok); e != nil {
		return nil, e
	}
	if !ok {
		return nil, core.Conflict
	}
	return obj{"ok": true}, r.Audit(r.DB, "ai.lab.forget", "本人网页会话")
}

func lookupProject(tx *gorm.DB, uid int64, key string) (labProject, error) {
	var p labProject
	code, vs, _ := strings.Cut(key, "@")
	if !config.LabName.MatchString(code) {
		return p, core.Denied
	}
	v, e := strconv.ParseInt(vs, 10, 64)
	if e != nil || v < 1 {
		return p, core.Denied
	}
	e = tx.Where("owner_id=? AND code=? AND NOT archived", uid, code).First(&p).Error
	if e != nil {
		return p, e
	}
	if p.Revision != v || p.key() != key {
		return p, core.Fail(409, "项目文件已变更，请核对新版本后重新提交")
	}
	return p, validProjectFiles(p.Files)
}

func lookupScript(db *gorm.DB, key string) (string, string, error) {
	name, path, _ := strings.Cut(key, ":")
	code, ver, _ := strings.Cut(name, "@")
	n, e := strconv.ParseInt(ver, 10, 64)
	if e != nil || n <= 0 || !identifier.MatchString(code) || !scriptFile(path) {
		return "", "", core.Bad("请选择已启用的技能及脚本版本")
	}
	var s skill
	if e := db.Where("code=? AND active AND NOT archived AND kind='chat'", code).First(&s).Error; e != nil {
		return "", "", e
	}
	body := s.Bundle.Files[path]
	if n != s.Revision || key != fmt.Sprintf("%s@%d:%s", code, n, path) || strings.TrimSpace(body) == "" || !utf8.ValidString(body) || len(body) > 16384 || strings.ContainsRune(body, 0) {
		return "", "", core.Conflict
	}
	lang := "python"
	if strings.HasSuffix(path, ".sh") {
		lang = "sh"
	}
	return lang, body, nil
}
