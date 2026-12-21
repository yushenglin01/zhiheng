package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"zhiheng/internal/core"
	"zhiheng/internal/editorial"
	"zhiheng/internal/store"
)

type contentWriting struct {
	Operation   string
	RunID       int64                `gorm:"primaryKey;autoIncrement:false"`
	Sources     []editorial.Citation `gorm:"serializer:json;type:jsonb"`
	Fingerprint string
}

func (contentWriting) TableName() string { return "content_writing" }

// Writing suggestions never replace an article on their own. Revalidate
// exact source revisions before dispatch, commit and return to the writer.
func authorizeWriting(db *gorm.DB, u core.Actor, d AgentRun) error {
	var w contentWriting
	if d.Kind != "chat" || d.ID < 1 {
		return core.Denied
	}
	if e := db.Where("run_id=?", d.ID).Take(&w).Error; e != nil {
		return e
	}
	if w.Operation == "template" && (d.State == "pending" || d.State == "queued" || d.State == "running") {
		if err := requireFeature(db, designAssistant, u.ID, 0); err != nil {
			return err
		}
	}
	_, e := contentDocs(db, u, w.Sources, true)
	return e
}
func (a *App) suggestContent(r *request) (any, error) {
	var p struct {
		Design    *editorial.Design `json:"design"`
		Spec      editorial.Story   `json:"spec"`
		Operation string            `json:"operation"`
		Notes     string            `json:"notes"`
		Key       string            `json:"key"`
		AgentID   int64             `json:"agentId"`
		SkillID   int64             `json:"skillId"`
		Consent   bool              `json:"consent"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.Operation == "template" {
		if err := requireFeature(r.DB, designAssistant, r.Actor.ID, 0); err != nil {
			return nil, err
		}
		// Only the design and instructions can reach the model for this operation.
		p.Spec = editorial.Story{Title: "模板", Layout: "article", Theme: "indigo", Audience: "department"}
	} else if p.Design != nil {
		return nil, core.Bad("仅模板设计允许提供原模板")
	}
	if e := p.Spec.Clean(); e != nil {
		return nil, e
	}
	remote := strings.HasSuffix(r.FullPath(), "/write")
	u := r.Actor
	if remote {
		if !p.Consent || !jobID.MatchString(p.Key) || p.AgentID < 1 || p.SkillID < 1 {
			return nil, core.Bad("请确认使用已授权的对话员工和本次材料")
		}
		var e error
		if u, e = delegatedIdentity(u, p.AgentID, writeCode); e != nil {
			return nil, e
		}
	}
	docs, e := contentDocs(r.DB, u, p.Spec.Sources, true)
	if e != nil {
		return nil, e
	}
	excerpts := []editorial.Material{}
	for _, d := range docs {
		excerpts = append(excerpts, editorial.Material{Title: d.Title, Excerpt: editorial.Excerpt(d.Body)})
	}
	profile, e := contentStyle(r.DB, u.ID)
	if e != nil {
		return nil, e
	}
	if !remote {
		body, e := p.Spec.Suggest(p.Operation, p.Notes, profile.Style, excerpts)
		if e != nil {
			return nil, e
		}
		p.Spec.Body = body
		if e = p.Spec.Clean(); e != nil {
			return nil, e
		}
		if _, e = contentDocs(r.DB, u, p.Spec.Sources, true); e != nil {
			return nil, e
		}
		if e = store.Fresh(r.DB, u); e != nil {
			return nil, e
		}
		return obj{"body": body}, nil
	}
	var prompt string
	if p.Operation == "template" {
		prompt, e = editorial.DesignPrompt(p.Design, p.Notes)
	} else {
		prompt, e = p.Spec.Prompt(p.Operation, p.Notes, profile.Style, excerpts)
	}
	if e != nil {
		return nil, e
	}
	fp := tokenHash(core.JSON(p))
	key := tokenHash("content/" + p.Key)
	var out AgentRun
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := a.reservePrivateJob(tx, u); e != nil {
			return e
		}
		if e := store.Fresh(tx, u); e != nil {
			return e
		}
		if _, e := contentDocs(tx, u, p.Spec.Sources, true); e != nil {
			return e
		}
		e := tx.Where("user_id=? AND public_key=?", u.ID, key).Take(&out).Error
		if e == nil {
			var job contentWriting
			if out.UserRevision != u.Revision || out.Delegation != writeCode || tx.Where("run_id=? AND fingerprint=?", out.ID, fp).Take(&job).Error != nil {
				return core.Conflict
			}
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		if e := a.prepareRun(tx, u, p.AgentID, r.RID, runInput{Key: key, SkillID: p.SkillID, Question: prompt}, &out); e != nil {
			return e
		}
		if out.Kind != "chat" {
			return core.Denied
		}
		out.Delegation = writeCode
		if e := tx.Create(&out).Error; e != nil {
			return e
		}
		if e := tx.Create(&contentWriting{Operation: p.Operation, RunID: out.ID, Fingerprint: fp, Sources: p.Spec.Sources}).Error; e != nil {
			return e
		}
		return r.Audit(tx, "content.write", fmt.Sprintf("员工 #%d · 任务 #%d · %s", p.AgentID, out.ID, p.Operation))
	})
	return obj{"id": out.ID, "state": out.State}, err
}
func (a *App) writtenContent(r *request) (any, error) {
	var d AgentRun
	if e := r.DB.Where("user_id=? AND user_revision=? AND delegation=?", r.Actor.ID, r.Actor.Revision, writeCode).First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	_, who, e := a.authorizeRun(r.DB, r.Actor, d)
	if e != nil {
		return nil, e
	}
	out := obj{"id": d.ID, "state": d.State}
	if d.State == "succeeded" {
		var answer aiAnswer
		if json.Unmarshal([]byte(d.Output), &answer) != nil || !editorial.Multiline(answer.Text, 12000) {
			return nil, core.Conflict
		}
		if e := a.verifyAnswer(r.Ctx(), r.DB, who, d, answer); e != nil {
			return nil, e
		}
		var record contentWriting
		if err := r.DB.Select("operation").Where("run_id=?", d.ID).Take(&record).Error; err != nil {
			return nil, err
		}
		if record.Operation == "template" {
			design, e := editorial.ParseDesign(answer.Text)
			if e != nil {
				return nil, e
			}
			out["design"] = design
		} else {
			out["body"] = answer.Text
		}
	}
	return out, nil
}
