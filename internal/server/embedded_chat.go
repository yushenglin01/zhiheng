package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type embeddedInput struct {
	Files      []fileUpload   `json:"files,omitempty"`
	FileID     int64          `json:"fileId,omitempty"`
	Consent    bool           `json:"consent,omitempty"`
	Arguments  map[string]any `json:"arguments,omitempty"`
	Ticket     string         `json:"ticket"`
	Key        string         `json:"key,omitempty"`
	Question   string         `json:"question,omitempty"`
	RunID      int64          `json:"runId,omitempty"`
	PreviousID *int64         `json:"previousId,omitempty"`
}

func (a *App) embedded(r *request, op string) (any, error) {
	// An embedded document never authenticates with ambient credentials.
	if r.GetHeader("Cookie") != "" || r.GetHeader("Authorization") != "" || r.GetHeader("Origin") != a.Cfg.PublicURL {
		return nil, core.Denied
	}
	if !a.limiter.Take("widget:"+r.ClientIP(), 1800, time.Minute) {
		return nil, core.Fail(429, "请稍后重试")
	}
	var p embeddedInput
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if len(p.Ticket) != 67 || !strings.HasPrefix(p.Ticket, "ze_") {
		return nil, core.Denied
	}
	digest := tokenHash(p.Ticket)
	if op == "send" {
		return a.embedSend(r, p, digest)
	}
	g, u, e := a.activeEmbed(r.DB, r, digest, false)
	if e != nil {
		return nil, e
	}
	switch op {
	case "close":
		return a.revokeEmbed(r, u, g.ID)
	case "check":
		return obj{"expiresAt": g.ExpiresAt}, nil
	case "read", "file":
		if p.RunID < 1 {
			return nil, core.Bad("请选择任务")
		}
		var d AgentRun
		if e := r.DB.Where("embed_id=? AND user_id=? AND delegation=?", g.ID, u.ID, embedCode).First(&d, p.RunID).Error; e != nil {
			return nil, e
		}
		out := obj{"id": d.ID, "state": d.State}
		if op == "file" {
			if !g.Attachments || d.FileCount == 0 || p.FileID < 1 || !agentAllowed(u, d.AgentID, "ai:agent:export") {
				return nil, core.Denied
			}
			if _, _, e = a.authorizeRun(r.DB, u, d); e != nil {
				return nil, e
			}
			files, e := loadFiles(r.DB, d)
			if e != nil {
				return nil, e
			}
			for _, file := range files {
				if file.ID != p.FileID {
					continue
				}
				if _, _, e = a.activeEmbed(r.DB, r, digest, false); e != nil {
					return nil, e
				}
				if e = store.Audit(r.DB, u, "portal.file", fmt.Sprintf("授权 #%d · 附件 #%d", g.ID, file.ID), "success", r.RID); e != nil {
					return nil, e
				}
				return fileUpload{Name: file.Name, Data: file.Content}, nil
			}
			return nil, core.Missing
		}
		if g.Attachments && d.FileCount > 0 {
			if _, _, e = a.authorizeRun(r.DB, u, d); e != nil {
				return nil, e
			}
			files, e := loadFiles(r.DB, d)
			if e != nil {
				return nil, e
			}
			for i := range files {
				files[i].Content = nil
				files[i].Extracted = ""
			}
			out["files"] = files
		}
		if d.State == "succeeded" {
			_, who, e := a.authorizeRun(r.DB, u, d)
			if e != nil {
				return nil, e
			}
			var ans aiAnswer
			if json.Unmarshal([]byte(d.Output), &ans) != nil {
				return nil, core.Conflict
			}
			if e := a.verifyAnswer(r.Ctx(), r.DB, who, d, ans); e != nil {
				return nil, e
			}
			text := ans.Text
			if ans.Evidence != nil {
				for _, q := range ans.Evidence.Quotes {
					text += "\n" + q.Text
				}
			}
			out["text"] = text
		}
		if _, _, e := a.activeEmbed(r.DB, r, digest, false); e != nil {
			return nil, e
		}
		return out, nil
	}
	return nil, core.Missing
}
func (a *App) reservePrivateJob(tx *gorm.DB, u core.Actor) error {
	if !a.limiter.Take("agent:"+u.Login, 30, time.Minute) {
		return core.Fail(429, "员工请求达到限额")
	}
	if e := tx.Exec("SELECT pg_advisory_xact_lock(716338110,?)", int32(u.ID)).Error; e != nil {
		return e
	}
	var n int64
	if e := tx.Model(&AgentRun{}).Where("user_id=? AND state IN ('pending','running','queued')", u.ID).Count(&n).Error; e != nil {
		return e
	}
	if n >= 20 {
		return core.Fail(429, "任务队列已满")
	}
	return nil
}
func (a *App) embedSend(r *request, p embeddedInput, digest string) (any, error) {
	p.Question = strings.TrimSpace(p.Question)
	if !core.Text(p.Question, 500) || !jobID.MatchString(p.Key) || p.PreviousID != nil && *p.PreviousID < 1 || p.RunID != 0 {
		return nil, core.Bad("请输入 1 至 500 字的单行问题")
	}
	var id int64
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		g, who, e := a.activeEmbed(tx, r, digest, true)
		if e != nil {
			return e
		}
		if len(p.Files) > 1 || len(p.Files) > 0 && !g.Attachments || len(p.Arguments) > 0 && !g.Tools {
			return core.Denied
		}
		files, e := preflightFiles(who, g.AgentID, p.Files, p.Consent)
		if e != nil {
			return e
		}
		args := ""
		if len(p.Arguments) > 0 {
			args = core.JSON(p.Arguments)
		}
		key := tokenHash("portal/" + digest + "/" + p.Key)
		var prev AgentRun
		e = tx.Select("id,question,previous_id,file_stamp,tool_arguments").Where("user_id=? AND embed_id=? AND public_key=?", who.ID, g.ID, key).Take(&prev).Error
		if e == nil {
			if prev.FileStamp != filesStamp(files) || prev.ToolArguments != args || prev.Question != p.Question || idValue(prev.PreviousID) != idValue(p.PreviousID) {
				return core.Conflict
			}
			id = prev.ID
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		if e := a.reservePrivateJob(tx, who); e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&AgentRun{}).Where("embed_id=? AND state IN ('queued','running','pending')", g.ID).Count(&n).Error; e != nil {
			return e
		}
		if n > 0 {
			return core.Fail(409, "请等待本次回复")
		}
		var d AgentRun
		if e := a.prepareRun(tx, who, g.AgentID, r.RID, runInput{checked: files, Arguments: p.Arguments, Key: key, SkillID: g.SkillID, SourceID: g.SourceID, Question: p.Question}, &d); e != nil {
			return e
		}
		if (d.Kind == "tool") != g.Tools || d.Kind == "tool" && d.State != "pending" {
			return core.Denied
		}
		d.Delegation = embedCode
		d.EmbedID = &g.ID
		if g.Tools {
			cfg, _, err := a.resolveEmployee(tx, who, d.AgentID, d.SkillID)
			if err != nil || cfg.MCP.Extension != nil {
				return core.Denied
			}
		}
		if p.PreviousID != nil {
			if d.Kind != "data" && d.Kind != "chat" {
				return core.Bad("该技能不支持多轮对话")
			}
			if _, e := previousRun(tx, d, *p.PreviousID); e != nil {
				return e
			}
			d.PreviousID = p.PreviousID
		}
		if e = tx.Create(&d).Error; e != nil {
			return e
		}
		if e = saveFiles(tx, d, files); e != nil {
			return e
		}
		id = d.ID
		if e = store.Fresh(tx, who); e != nil {
			return e
		}
		return store.Audit(tx, who, "portal.ask", fmt.Sprintf("%s · 授权 #%d · 任务 #%d", g.Alias, g.ID, d.ID), "success", r.RID)
	})
	return obj{"id": id}, err
}
