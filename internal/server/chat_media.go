package server

import (
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type creationRequest struct {
	Provider string `json:"provider"`
	Voice    string `json:"voice,omitempty"`
	Confirm  bool   `json:"confirm"`
}

func (a *App) creationChoice(u core.Actor, d AgentRun) bool {
	c, ok := a.Cfg.Services.Media[d.ArtifactProvider]
	return ok && d.Kind == "chat" && d.TokenID == nil && d.EmbedID == nil && d.BoardID == nil && d.FlowRunID == nil && d.Delegation == "" && c.Allows(u) && c.Kind == d.ArtifactKind && tokenHash(core.JSON(c)) == d.ArtifactStamp && agentAllowed(u, d.AgentID, "ai:media:chat") && u.Can("ai:media:view") && u.Can("ai:media:generate")
}
func (a *App) chooseCreation(u core.Actor, d *AgentRun, p runInput) error {
	v := p.Creation
	if v == nil {
		return nil
	}
	c, ok := a.Cfg.Services.Media[v.Provider]
	if !ok || !v.Confirm || c.Kind == "stt" || p.ReplaceID != nil || strings.HasPrefix(p.Question, "/目标") {
		return core.Denied
	}
	d.ArtifactProvider = v.Provider
	d.ArtifactKind = c.Kind
	d.ArtifactVoice = v.Voice
	d.ArtifactStamp = tokenHash(core.JSON(c))
	if !a.creationChoice(u, *d) {
		return core.Denied
	}
	if c.Kind == "tts" && !slices.Contains(c.Voices, v.Voice) || c.Kind != "tts" && v.Voice != "" {
		return core.Bad("请核对创作音色")
	}
	if c.Kind == "edit" && (len(p.checked) != 1 || !strings.HasPrefix(p.checked[0].MIME, "image/")) {
		return core.Bad("图像编辑需要一张原图")
	}
	return nil
}
func creationPrompt(kind string) string {
	if kind == "" {
		return ""
	}
	typ := map[string]string{"image": "图片", "edit": "图像修改", "video": "视频", "music": "音乐", "model3d": "三维模型", "tts": "配音"}[kind]
	goal := "只生成可交给生成服务的完整创作指令"
	if kind == "tts" {
		goal = "只输出适合直接朗读的正文，不含标题标记或舞台指令"
	}
	return "\n本轮用户已指定" + typ + "工具。" + goal + "。不声称作品已经生成，不包含凭据、身份或接口地址，最多 3500 字。"
}

// The user selects the only callable target. Model output becomes plain
// material, never a service name, authorization decision or file path.
func (a *App) launchCreation(tx *gorm.DB, u core.Actor, d AgentRun, answer aiAnswer) error {
	if e := requireFeature(tx, chatCreation, u.ID, 0); e != nil {
		return e
	}
	if !a.creationChoice(u, d) || d.ThreadID == nil {
		return core.Denied
	}
	req := mediaRequest{Key: tokenHash(fmt.Sprintf("artifact/%d/%s", d.ID, d.PublicKey)), RunID: &d.ID, Provider: d.ArtifactProvider, Voice: d.ArtifactVoice, Prompt: answer.Text, Consent: true}
	if d.ArtifactKind == "edit" {
		files, e := loadFiles(tx, d)
		if e != nil {
			return e
		}
		if len(files) != 1 {
			return core.Conflict
		}
		req.File = &fileUpload{Name: files[0].Name, Data: files[0].Content}
	}
	got, e := a.queueMedia(&request{DB: tx, Actor: u, RID: d.RequestID}, req, nil)
	if e != nil {
		code, msg := core.Public(e)
		if code >= 500 {
			return e
		}
		if e = tx.Model(&d).Update("artifact_error", msg).Error; e != nil {
			return e
		}
		return store.Audit(tx, u, "media.chat.blocked", fmt.Sprint(d.ID), "denied", d.RequestID)
	}
	return tx.Model(&d).Update("artifact_id", got.(mediaJob).ID).Error
}
func (a *App) mediaStatus(r *request) (any, error) {
	var d mediaJob
	if e := mediaOwner(r.DB, r.Actor).First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	if _, e := a.mediaScope(r.DB, r.Actor, d, "view"); e != nil {
		return nil, e
	}
	// A polling response never needs the prompt or provider credentials.
	d.Prompt = ""
	return d, store.Fresh(r.DB, r.Actor)
}
