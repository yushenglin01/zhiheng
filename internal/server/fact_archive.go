package server

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

const factFormat = "zhiheng.employee-memory.v1"

var factLayers = []string{"profile", "fact", "daily"}

type factManifest struct {
	Format string   `json:"format"`
	Skills []string `json:"skills"`
}
type factBundle struct {
	Notes []archiveNote
	Facts []FactText
}
type factArchive map[string]factBundle

func (v factArchive) pack() ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(path string, item any) error {
		f, e := z.Create(path)
		if e != nil {
			return e
		}
		_, e = io.WriteString(f, core.JSON(item))
		return e
	}
	names := []string{}
	for name := range v {
		names = append(names, name)
	}
	slices.Sort(names)
	if e := add("manifest.json", factManifest{factFormat, names}); e != nil {
		return nil, e
	}
	for _, name := range names {
		if !identifier.MatchString(name) {
			return nil, core.Bad("请核对技能编码")
		}
		row := v[name]
		if e := add(name+"/notes.json", row.Notes); e != nil {
			return nil, e
		}
		for _, kind := range factLayers {
			values := []FactText{}
			for _, x := range row.Facts {
				if x.Layer == kind {
					values = append(values, x)
				}
			}
			if e := add(name+"/"+kind+".json", values); e != nil {
				return nil, e
			}
		}
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	if buf.Len() > 2<<20 {
		return nil, core.Bad("快照超过 2 MiB")
	}
	return buf.Bytes(), nil
}
func unpackFacts(raw []byte) (factArchive, error) {
	bad := core.Bad("请使用有效的员工记忆快照，勿添加额外文件或敏感内容")
	if len(raw) == 0 || len(raw) > 2<<20 {
		return nil, bad
	}
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(z.File) < 5 || len(z.File) > 33 {
		return nil, bad
	}
	files := map[string]string{}
	left := 4 << 20
	for _, f := range z.File {
		if _, ok := files[f.Name]; ok || !f.Mode().IsRegular() || f.UncompressedSize64 > 384<<10 || int(f.UncompressedSize64) > left {
			return nil, bad
		}
		r, e := f.Open()
		if e != nil {
			return nil, bad
		}
		body, e := io.ReadAll(io.LimitReader(r, (384<<10)+1))
		r.Close()
		if e != nil || len(body) != int(f.UncompressedSize64) {
			return nil, bad
		}
		left -= len(body)
		files[f.Name] = string(body)
	}
	var manifest factManifest
	if !parseGuide(files["manifest.json"], &manifest) || manifest.Format != factFormat || len(manifest.Skills) < 1 || len(manifest.Skills) > 8 || len(files) != 1+len(manifest.Skills)*4 {
		return nil, bad
	}
	out := factArchive{}
	for _, name := range manifest.Skills {
		if _, found := out[name]; found || !identifier.MatchString(name) {
			return nil, bad
		}
		b := factBundle{Facts: []FactText{}}
		if !parseGuide(files[name+"/notes.json"], &b.Notes) || b.Notes == nil || len(b.Notes) > 40 {
			return nil, bad
		}
		seen := map[string]bool{}
		for _, n := range b.Notes {
			if !slices.Contains([]string{"preference", "question"}, n.Kind) || !core.Text(n.Body, 500) || n.Kind == "preference" && !core.Text(n.Body, 240) || privatePref.MatchString(n.Body) || seen[n.Kind+n.Body] {
				return nil, bad
			}
			seen[n.Kind+n.Body] = true
		}
		for _, kind := range factLayers {
			var group []FactText
			if !parseGuide(files[name+"/"+kind+".json"], &group) || group == nil || len(b.Facts)+len(group) > 128 {
				return nil, bad
			}
			for _, x := range group {
				if x.Layer != kind || !x.valid() || seen[x.key()] {
					return nil, bad
				}
				seen[x.key()] = true
				b.Facts = append(b.Facts, x)
			}
		}
		out[name] = b
	}
	return out, nil
}
func (a *App) collectFacts(db *gorm.DB, r *request) (factArchive, map[string]factScope, error) {
	base, e := a.factAccess(db, r)
	if e != nil {
		return nil, nil, e
	}
	var emp assistant
	if e = db.First(&emp, base.AgentID).Error; e != nil {
		return nil, nil, e
	}
	out := factArchive{}
	targets := map[string]factScope{}
	for _, id := range emp.skillIDs() {
		c, _, e := a.resolveEmployee(db, r.Actor, base.AgentID, id)
		if e != nil {
			continue
		}
		scope := factScope{base.OwnerID, base.AgentID, id}
		b := factBundle{Notes: []archiveNote{}, Facts: []FactText{}}
		var notes []privateNote
		if e = noteScope(db, scope.OwnerID, scope.AgentID, id).Order("id").Limit(40).Find(&notes).Error; e != nil {
			return nil, nil, e
		}
		for _, n := range notes {
			if !privatePref.MatchString(n.Body) {
				b.Notes = append(b.Notes, archiveNote{n.Body, n.Kind, n.Pinned, n.ExpiresAt})
			}
		}
		if c.Skill.Kind == "chat" {
			var facts []factItem
			if e = scope.query(db).Where("state='active' AND journal_id IS NULL AND confidence>=50").Order("id").Limit(128).Find(&facts).Error; e != nil {
				return nil, nil, e
			}
			for _, v := range facts {
				if a.factSource(db, r.Actor, v) == nil {
					b.Facts = append(b.Facts, v.FactText)
				}
			}
		}
		targets[c.Skill.Code] = scope
		out[c.Skill.Code] = b
	}
	return out, targets, nil
}
func (a *App) downloadFacts(r *request) (any, error) {
	archive, _, e := a.collectFacts(r.DB, r)
	if e != nil {
		return nil, e
	}
	body, e := archive.pack()
	if e != nil {
		return nil, e
	}
	if e = store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "ai.memory.export", fmt.Sprintf("员工 #%d · %d 项技能", r.ID(), len(archive))); e != nil {
		return nil, e
	}
	r.Header("Content-Disposition", fmt.Sprintf("attachment; filename=zhiheng-memory-%d.zip", r.ID()))
	r.Data(200, "application/zip", body)
	return nil, nil
}
func (a *App) importFacts(r *request) (any, error) {
	var in struct {
		Data    []byte `json:"data"`
		Token   string `json:"token"`
		Confirm bool   `json:"confirm"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	parsed, e := unpackFacts(in.Data)
	if e != nil {
		return nil, e
	}
	out := obj{}
	e = r.manage(func(tx *gorm.DB) error {
		current, targets, e := a.collectFacts(tx, r)
		if e != nil {
			return e
		}
		token := tokenHash(core.JSON([]any{r.Actor.ID, r.Actor.Revision, r.ID(), targets, current, tokenHash(string(in.Data))}))
		if in.Confirm && token != in.Token {
			return core.Conflict
		}
		adds, conflicts, skip := 0, 0, 0
		changes := []obj{}
		for name, b := range parsed {
			s, ok := targets[name]
			if !ok {
				return core.Bad("快照中的技能未授权或尚未绑定，请核对技能编码")
			}
			var sk skill
			if e = tx.First(&sk, s.SkillID).Error; e != nil {
				return e
			}
			if sk.Kind != "chat" && len(b.Facts) > 0 {
				return core.Bad("仅对话技能可以接收事实")
			}
			for _, n := range b.Notes {
				if sk.Kind != "chat" && n.Kind == "preference" {
					return core.Denied
				}
				if n.ExpiresAt != nil && !n.ExpiresAt.After(time.Now()) || slices.ContainsFunc(current[name].Notes, func(x archiveNote) bool { return x.Kind == n.Kind && x.Body == n.Body }) {
					skip++
					continue
				}
				changes = append(changes, obj{"skill": name, "layer": n.Kind, "label": "个人记忆", "after": n.Body})
				adds++
				if in.Confirm {
					cfg := memorySettings{OwnerID: s.OwnerID, AgentID: s.AgentID, SkillID: s.SkillID}
					if e := cfg.insertNote(tx, &privateNote{OwnerID: s.OwnerID, AgentID: s.AgentID, SkillID: s.SkillID, Kind: n.Kind, Revision: 1, Body: n.Body, Pinned: n.Pinned, ExpiresAt: n.ExpiresAt}); e != nil {
						return e
					}
				}
			}
			for _, f := range b.Facts {
				previous, e := s.current(tx, f)
				if e != nil {
					return e
				}
				if previous.ID > 0 && a.factSource(tx, r.Actor, previous) != nil {
					return core.Conflict
				}
				if previous.ID > 0 && previous.Body == f.Body {
					skip++
					continue
				}
				if previous.ID > 0 {
					conflicts++
				} else {
					adds++
				}
				changes = append(changes, obj{"skill": name, "layer": f.Layer, "label": strings.Join([]string{f.File, f.Section, f.Label}, " / "), "before": previous.Body, "after": f.Body})
				if in.Confirm {
					if _, e = s.insert(tx, f, nil, nil, true); e != nil {
						return e
					}
				}
			}
		}
		out = obj{"token": token, "skills": len(parsed), "added": adds, "conflicts": conflicts, "skipped": skip, "changes": changes, "applied": in.Confirm}
		return r.Audit(tx, "ai.memory.import", fmt.Sprintf("员工 #%d · 确认=%t · 新增=%d · 冲突=%d", r.ID(), in.Confirm, adds, conflicts))
	})
	return out, e
}
