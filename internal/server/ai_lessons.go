package server

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"strings"
	"time"
	"unicode/utf8"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
)

func (a *App) marketRoutes(g *gin.RouterGroup) {
	a.publicMarketRoutes(g)
	g.GET("/skill-assets/:ref", a.wrap("ai:skill:view", a.assetDownload))
	g.GET("/market", a.wrap("ai:skill:view", a.market))
	g.GET("/market/:id", a.wrap("ai:skill:view", a.viewOffer))
	g.POST("/market/:id/install", a.wrap("ai:skill:create", a.installSkill))
	g.DELETE("/market/:id", a.wrap("ai:skill:publish", a.withdrawOffer))
	g.POST("/skills/:id/publish", a.wrap("ai:skill:publish", a.publishSkill))
	g.POST("/skills/bundle", a.wrap("ai:skill:create", a.bundlePreview))
	g.GET("/skills/:id/bundle", a.wrap("ai:skill:view", a.bundleExport))
	g.GET("/skills/:id/lessons", a.wrap("ai:skill:review", a.lessons))
	g.GET("/runs/:id/lesson", a.wrap("ai:agent:teach", a.lessonDraft))
	g.POST("/runs/:id/lesson", a.wrap("ai:agent:teach", a.proposeLesson))
	g.POST("/lessons/:id/decision", a.wrap("ai:skill:review", a.lessonDecision))
	g.GET("/lessons", a.wrap("ai:agent:teach", a.myLessons))
	g.DELETE("/lessons/:id", a.wrap("ai:agent:teach", a.revokeLesson))
}

type learning struct {
	ID          int64     `json:"id"`
	SkillID     int64     `json:"skillId"`
	AgentID     int64     `json:"agentId"`
	OwnerID     int64     `json:"-"`
	RunID       int64     `json:"-"`
	Reviewer    *int64    `json:"-"`
	Kind        string    `json:"kind"`
	Content     string    `json:"content"`
	Example     string    `json:"example"`
	Replacement string    `json:"replacement"`
	State       string    `json:"state"`
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	Revision    int64     `json:"revision"`
	Mine        bool      `json:"mine" gorm:"-"`
}

func (learning) TableName() string { return "ai_lessons" }

// Generate a candidate from an explicit correction, never from a result,
// hidden model state, a tool argument, or another person's conversation.
func extractLesson(kind, question string) learning {
	v := learning{Kind: kind}
	text := strings.TrimSpace(question)
	if kind == "chat" {
		for _, marker := range []string{"以后", "下次", "请记住", "注意"} {
			if _, s, ok := strings.Cut(text, marker); ok {
				line, _, _ := strings.Cut(strings.TrimLeft(s, " ：:，"), "\n")
				if core.Text(line, 500) {
					v.Content = line
					break
				}
			}
		}
	} else {
		for _, delimiter := range []string{"改为", "应写成", "更正为", "指的是"} {
			left, right, ok := strings.Cut(text, delimiter)
			left = strings.Trim(strings.TrimPrefix(left, "把"), "“”‘’ ，")
			right = strings.Trim(right, "“”‘’ 。")
			if ok && core.Text(left, 500) && core.Text(right, 500) && left != right {
				v.Example = left
				v.Replacement = right
				v.Content = "统一业务用语"
				break
			}
		}
	}
	return v
}
func (a *App) lessonSource(db *gorm.DB, r *request) (AgentRun, skill, error) {
	var d AgentRun
	if e := db.Where("flow_run_id IS NULL AND board_id IS NULL AND user_id=? AND user_revision=? AND state IN ('succeeded','failed')", r.Actor.ID, r.Actor.Revision).First(&d, r.ID()).Error; e != nil {
		return d, skill{}, e
	}
	if !agentAllowed(r.Actor, d.AgentID, "ai:agent:teach") {
		return d, skill{}, core.Denied
	}
	c, _, e := a.authorizeRun(db, r.Actor, d)
	if e != nil {
		return d, skill{}, e
	}
	if c.Skill.Builtin || d.Kind == "tool" {
		return d, c.Skill, core.Bad("仅自建非工具技能可学习经验，请先从技能市场安装副本")
	}
	return d, c.Skill, nil
}
func (a *App) lessonDraft(r *request) (any, error) {
	d, s, e := a.lessonSource(r.DB, r)
	if e != nil {
		return nil, e
	}
	v := extractLesson(d.Kind, d.Question)
	v.SkillID = s.ID
	return v, nil
}
func (a *App) proposeLesson(r *request) (any, error) {
	var p struct {
		Content     string `json:"content"`
		Example     string `json:"example"`
		Replacement string `json:"replacement"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var v learning
	err := r.manage(func(tx *gorm.DB) error {
		d, s, e := a.lessonSource(tx, r)
		if e != nil {
			return e
		}
		if !core.Text(p.Content, 500) || d.Kind == "chat" && (p.Example != "" || p.Replacement != "") || d.Kind != "chat" && (!core.Text(p.Example, 500) || !core.Text(p.Replacement, 500) || p.Example == p.Replacement) {
			return core.Bad("请填写通用经验，问数或知识技能需指定完整匹配的问题和改写")
		}
		var count int64
		if e := tx.Model(&v).Where("owner_id=? AND state='pending'", r.Actor.ID).Count(&count).Error; e != nil {
			return e
		}
		if count >= 50 {
			return core.Bad("请先处理待审经验")
		}
		v = learning{OwnerID: r.Actor.ID, RunID: d.ID, AgentID: d.AgentID, SkillID: s.ID, Kind: d.Kind, Content: p.Content, Example: p.Example, Replacement: p.Replacement, State: "pending", Revision: 1}
		if e := tx.Create(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.lesson.propose", fmt.Sprint(v.ID))
	})
	return v, err
}
func (a *App) lessons(r *request) (any, error)   { return lessonList(r, false) }
func (a *App) myLessons(r *request) (any, error) { return lessonList(r, true) }
func lessonList(r *request, mine bool) (any, error) {
	var rows []learning
	q := r.DB
	if mine {
		q = q.Where("owner_id=?", r.Actor.ID)
	} else {
		q = q.Where("skill_id=?", r.ID())
	}
	if e := q.Order("(state='pending') DESC,(state='accepted') DESC,id DESC").Limit(300).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := []learning{}
	for _, v := range rows {
		if !mine && !agentAllowed(r.Actor, v.AgentID, "ai:skill:review") || mine && !agentAllowed(r.Actor, v.AgentID, "ai:agent:teach") {
			continue
		}
		v.Mine = v.OwnerID == r.Actor.ID
		out = append(out, v)
	}
	return out, nil
}
func (a *App) revokeLesson(r *request) (any, error)   { return a.changeLesson(r, true) }
func (a *App) lessonDecision(r *request) (any, error) { return a.changeLesson(r, false) }
func (a *App) changeLesson(r *request, mine bool) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Action   string `json:"action"`
		Reason   string `json:"reason"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if mine {
		p.Action = "revoked"
		p.Reason = "本人撤回"
	}
	if !core.Text(p.Reason, 240) {
		return nil, core.Bad("请填写处理原因")
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		var v learning
		if e := tx.First(&v, r.ID()).Error; e != nil {
			return e
		}
		if mine && (v.OwnerID != r.Actor.ID || !agentAllowed(r.Actor, v.AgentID, "ai:agent:teach")) || !mine && (r.Actor.ID == v.OwnerID || !agentAllowed(r.Actor, v.AgentID, "ai:skill:review")) {
			return core.Denied
		}
		if p.Revision != v.Revision || !(v.State == "pending" && (p.Action == "accepted" || p.Action == "rejected" || mine) || v.State == "accepted" && p.Action == "revoked") {
			return core.Conflict
		}
		if p.Action == "accepted" {
			if e := skillEditable(tx, v.SkillID); e != nil {
				return e
			}
			var count int64
			if e := tx.Model(&v).Where("skill_id=? AND state='accepted'", v.SkillID).Count(&count).Error; e != nil {
				return e
			}
			if count >= 8 {
				return core.Bad("每个技能最多保留 8 条有效经验")
			}
		}
		if p.Action == "accepted" || v.State == "accepted" {
			result := tx.Model(&skill{}).Where("id=? AND NOT builtin AND kind=?", v.SkillID, v.Kind).Update("revision", gorm.Expr("revision+1"))
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return core.Conflict
			}
		}
		v.State = p.Action
		v.Reason = p.Reason
		v.Revision++
		v.Reviewer = &r.Actor.ID
		if e := tx.Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.lesson."+v.State, fmt.Sprint(v.ID))
	})
}

func (a *App) renderSkill(tx *gorm.DB, c workerConfig, question string) (string, error) {
	if c.Skill.Kind != "chat" {
		for _, v := range c.Lessons {
			if question == v.Example {
				question = v.Replacement
				break
			}
		}
	}
	if b := c.Skill.Bundle.Module; len(b) > 0 {
		if err := a.checkBundle(tx.Statement.Context, c.Skill); err != nil {
			return "", err
		}
		v, e := extensions.Transform(tx.Statement.Context, b, extensions.Digest(b), question, false)
		if e != nil || strings.TrimSpace(v) == "" || utf8.RuneCountInString(v) > 4000 {
			return "", core.Bad("受限扩展处理失败、超时或结果超限")
		}
		question = v
	}
	return strings.Replace(c.Skill.Template, "{{question}}", question, 1), nil
}
