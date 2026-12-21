package server

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/channels"
	"zhiheng/internal/core"
)

// A link is pinned to one authenticated sender, agent and workspace. Private
// and group turns use distinct scopes. Never store a raw room identifier.
type imContext struct {
	LinkID          int64  `gorm:"primaryKey;autoIncrement:false"`
	Scope           string `gorm:"primaryKey"`
	Latest, ModelID *int64
	UpdatedAt       time.Time
}

func (imContext) TableName() string { return "im_contexts" }
func (c *imContext) store(tx *gorm.DB) error {
	c.UpdatedAt = time.Now()
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "link_id"}, {Name: "scope"}}, DoUpdates: clause.AssignmentColumns([]string{"latest", "model_id", "updated_at"})}).Create(c).Error
}
func channelConversation(tx *gorm.DB, l imLink, m channels.Message) (imContext, error) {
	v := imContext{LinkID: l.ID, Scope: tokenHash(core.JSON([]string{m.Remote, m.Room}))}
	if !l.Follow {
		return v, nil
	}
	e := tx.Where("link_id=? AND scope=? AND updated_at>now()-interval '24 hours'", v.LinkID, v.Scope).Take(&v).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return v, nil
	}
	return v, e
}
func continueChannel(tx *gorm.DB, d *AgentRun, t imContext) error {
	var prev AgentRun
	if e := tx.Where("user_id=? AND agent_id=? AND user_revision=?", d.UserID, d.AgentID, d.UserRevision).First(&prev, *t.Latest).Error; e != nil {
		return core.Denied
	}
	switch prev.State {
	case "queued", "pending", "running":
		return core.Fail(409, "前一轮仍在处理，请稍后重试")
	case "succeeded":
		if _, e := previousRun(tx, *d, prev.ID); e != nil {
			return core.Fail(409, "会话配置或资料版本已更新，请发送 /new 开始新对话")
		}
		d.PreviousID = t.Latest
	}
	return nil
}
func (a *App) channelCommand(tx *gorm.DB, u core.Actor, l imLink, m channels.Message, row *imMessage, t imContext) error {
	switch {
	case m.Text == "/new":
		row.Topic = "reset"
		t.Latest = nil
		t.ModelID = nil
	case m.Text == "/help":
		row.Topic = "help"
		return nil
	case strings.HasPrefix(m.Text, "/model "):
		id, e := strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(m.Text, "/model ")), 10, 64)
		if e != nil || id <= 0 {
			return core.Bad("请指定获准的模型编号")
		}
		if _, _, e := a.resolveWithOverride(tx, u, l.AgentID, l.SkillID, &id); e != nil {
			return e
		}
		row.Topic = "model"
		t.ModelID = &id
		t.Latest = nil
	default:
		return core.Bad("不支持此命令，请发送 /help")
	}
	return t.store(tx)
}
