package server

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/core"
)

const governCode = "ai:skill:govern"
const deriveCode = "ai:skill:derive"

func (a *App) skillMaintenanceRoutes(g *gin.RouterGroup) {
	x := g.Group("/skill-lab")
	x.GET("", a.wrap("ai:skill:view", a.skillDashboard))
	x.PUT("/:id/lock", a.wrap(governCode, a.toggleSkillLock))
	x.POST("/preview", a.wrap(governCode, a.batchPlan))
	x.POST("/apply", a.wrap(governCode, a.batchApply))
	x.POST("/suggestions", a.wrap("ai:skill:suggest", a.suggestSkill))
	x.POST("/suggestions/:id", a.wrap("ai:skill:review", a.reviewSkillSuggestion))
	x.GET("/sources", a.wrap(deriveCode, a.skillInputs))
	x.POST("/draft", a.wrap(deriveCode, a.deriveSkill))
}

type skillLock struct {
	SkillID   int64     `json:"skillId" gorm:"primaryKey;autoIncrement:false"`
	OwnerID   int64     `json:"ownerId"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
}

func (skillLock) TableName() string { return "ai_skill_locks" }
func skillEditable(tx *gorm.DB, id int64) error {
	var n int64
	if e := tx.Model(&skill{}).Where("id=? AND NOT archived AND NOT EXISTS (SELECT 1 FROM ai_skill_locks WHERE skill_id=ai_skills.id)", id).Count(&n).Error; e != nil {
		return e
	}
	if n != 1 {
		return core.Fail(409, "技能已锁定或归档，请先检查治理记录")
	}
	return nil
}
func (a *App) toggleSkillLock(r *request) (any, error) {
	var p struct {
		Revision int64      `json:"revision"`
		Lock     bool       `json:"lock"`
		Reason   string     `json:"reason"`
		Since    *time.Time `json:"since"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Reason, 160) {
		return nil, core.Bad("请填写变更原因")
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		var s skill
		if e := tx.Where("NOT builtin AND NOT archived").First(&s, r.ID()).Error; e != nil {
			return e
		}
		if s.Revision != p.Revision {
			return core.Conflict
		}
		if p.Lock {
			op := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&skillLock{SkillID: s.ID, OwnerID: r.Actor.ID, Reason: p.Reason})
			if op.Error != nil {
				return op.Error
			}
			if op.RowsAffected != 1 {
				return core.Conflict
			}
		} else {
			q := tx.Where("skill_id=? AND created_at=?", s.ID, p.Since)
			if !r.Actor.Admin() {
				q = q.Where("owner_id=?", r.Actor.ID)
			}
			op := q.Delete(&skillLock{})
			if op.Error != nil {
				return op.Error
			}
			if op.RowsAffected != 1 {
				return core.Conflict
			}
		}
		return r.Audit(tx, "skill.lock", fmt.Sprintf("#%d · 锁定=%t · %s", s.ID, p.Lock, p.Reason))
	})
}

type skillUsage struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Revision   int64      `json:"revision"`
	Active     bool       `json:"active"`
	Archived   bool       `json:"archived"`
	MergedInto int64      `json:"mergedInto,omitempty"`
	Calls      int64      `json:"calls"`
	Recent     int64      `json:"recent"`
	Last       *time.Time `json:"last,omitempty"`
	Bindings   int64      `json:"bindings"`
}

func skillStats(db *gorm.DB, ids []int64) ([]skillUsage, error) {
	out := []skillUsage{}
	sql := `SELECT s.id,s.name,s.kind,s.active,s.archived,s.merged_into,s.revision,
 (SELECT count(*) FROM ai_agents a WHERE a.skill_id=s.id OR a.extra_skills @> jsonb_build_array(s.id))+
 (SELECT count(*) FROM ai_defaults d WHERE d.skills @> jsonb_build_array(s.id))+
 (SELECT count(*) FROM ai_market m WHERE m.source_id=s.id AND withdrawn_at IS NULL)+
 (SELECT count(*) FROM im_links l WHERE l.skill_id=s.id AND enabled)+
 (SELECT count(*) FROM ai_triggers t WHERE t.enabled AND NOT t.archived AND t.spec->>'skillId'=s.id::text)+
 (SELECT count(*) FROM ai_runs r WHERE r.skill_id=s.id AND r.state IN ('pending','queued','running')) AS bindings,
 count(h.id) AS calls,count(h.id) FILTER(WHERE h.created_at>now()-interval '30 days') AS recent,max(h.created_at) AS last
 FROM ai_skills s LEFT JOIN ai_runs h ON h.skill_id=s.id WHERE NOT s.builtin`
	args := []any{}
	if len(ids) > 0 {
		sql += " AND s.id IN ?"
		args = append(args, ids)
	}
	e := db.Raw(sql+" GROUP BY s.id ORDER BY s.id", args...).Scan(&out).Error
	return out, e
}

type batchSelection struct {
	IDs     []int64 `json:"ids"`
	Target  int64   `json:"target"`
	Restore int64   `json:"restore"`
}
type skillBatch struct {
	ID          int64          `json:"id"`
	OperatorID  int64          `json:"operatorId"`
	Action      string         `json:"action"`
	Selection   batchSelection `json:"selection" gorm:"serializer:json"`
	BeforeData  []skill        `json:"-" gorm:"serializer:json"`
	AfterDigest string         `json:"-"`
	CreatedAt   time.Time      `json:"createdAt"`
}

func (skillBatch) TableName() string { return "ai_skill_batches" }
func (a *App) skillDashboard(r *request) (any, error) {
	locks := []skillLock{}
	stats := []skillUsage{}
	batches := []skillBatch{}
	suggestions := []skillSuggestion{}
	if e := r.DB.Find(&locks).Error; e != nil {
		return nil, e
	}
	if r.Actor.Can(governCode) {
		var e error
		if stats, e = skillStats(r.DB, nil); e != nil {
			return nil, e
		}
		if e = r.DB.Omit("BeforeData", "AfterDigest").Order("id DESC").Limit(80).Find(&batches).Error; e != nil {
			return nil, e
		}
	}
	if r.Actor.Can("ai:skill:suggest") || r.Actor.Can("ai:skill:review") {
		q := r.DB
		if !r.Actor.Can("ai:skill:review") {
			q = q.Where("author_id=?", r.Actor.ID)
		}
		if e := q.Order("state='pending' DESC,id DESC").Limit(150).Find(&suggestions).Error; e != nil {
			return nil, e
		}
	}
	return obj{"usage": stats, "locks": locks, "batches": batches, "suggestions": suggestions, "me": r.Actor.ID}, nil
}

type skillChange struct {
	Selection batchSelection `json:"selection"`
	Token     string         `json:"token"`
}
type skillImpact struct {
	Token         string       `json:"token"`
	Action        string       `json:"action"`
	Usage         []skillUsage `json:"usage"`
	Effects       []string     `json:"effects"`
	Blockers      []string     `json:"blockers"`
	before, after []skill
}

func mergeSkill(into *skill, from skill) error {
	if into.Kind != from.Kind || into.Template != from.Template || from.Kind == "tool" || len(from.Bundle.Module) > 0 || len(into.Bundle.Module) > 0 {
		return core.Bad("只能合并同类同模板、无执行模块的普通技能")
	}
	if from.Prompt != "" && from.Prompt != into.Prompt {
		into.Prompt = strings.TrimSpace(into.Prompt + "\n\n" + from.Prompt)
	}
	if into.Bundle.Files == nil {
		into.Bundle.Files = map[string]string{}
	}
	if into.Bundle.Assets == nil {
		into.Bundle.Assets = map[string]skillAsset{}
	}
	for k, v := range from.Bundle.Files {
		if old, ok := into.Bundle.Files[k]; ok && old != v {
			return core.Bad("附件内容冲突，请先调整文件名")
		}
		into.Bundle.Files[k] = v
	}
	for k, v := range from.Bundle.Assets {
		if old, ok := into.Bundle.Assets[k]; ok && old.Digest != v.Digest {
			return core.Bad("二进制附件冲突，请先调整文件名")
		}
		into.Bundle.Assets[k] = v
	}
	into.Active = false
	if e := validateSkill(into); e != nil {
		return e
	}
	return into.Bundle.valid()
}
func (a *App) calculateImpact(tx *gorm.DB, u core.Actor, p batchSelection) (skillImpact, error) {
	out := skillImpact{Action: "archive", Blockers: []string{}, Effects: []string{}}
	ids := slices.Clone(p.IDs)
	var snap skillBatch
	if p.Restore != 0 {
		if p.Restore < 1 || len(ids) != 0 || p.Target != 0 {
			return out, core.Bad("恢复时仅指定一个快照")
		}
		if e := tx.First(&snap, p.Restore).Error; e != nil {
			return out, e
		}
		for _, s := range snap.BeforeData {
			ids = append(ids, s.ID)
		}
		out.Action = "restore"
	} else if p.Target != 0 {
		out.Action = "merge"
		ids = append(ids, p.Target)
	}
	if len(ids) == 0 || len(ids) > 30 || !unique(ids) || slices.Min(ids) < 1 || out.Action == "merge" && len(ids) < 2 {
		return out, core.Bad("请选择不重复的技能，每批最多 30 项")
	}
	if e := tx.Where("NOT builtin AND id IN ?", ids).Order("id").Find(&out.before).Error; e != nil {
		return out, e
	}
	if len(out.before) != len(ids) {
		return out, core.Missing
	}
	var e error
	if out.Usage, e = skillStats(tx, ids); e != nil {
		return out, e
	}
	if len(out.Usage) != len(ids) {
		return out, core.Conflict
	}
	var locks []skillLock
	if e = tx.Where("skill_id IN ?", ids).Find(&locks).Error; e != nil {
		return out, e
	}
	if len(locks) > 0 {
		out.Blockers = append(out.Blockers, "包含锁定技能")
	}
	if p.Restore > 0 && tokenHash(core.JSON(out.before)) != snap.AfterDigest {
		out.Blockers = append(out.Blockers, "快照后技能已变更，不允许覆盖当前版本")
	}
	dest := slices.IndexFunc(out.before, func(v skill) bool { return v.ID == p.Target })
	// Decode a deep copy to prevent aliasing the retained maps.
	if !parseGuide(core.JSON(out.before), &out.after) {
		return out, core.Conflict
	}
	for i, v := range out.before {
		if out.Usage[i].Bindings > 0 {
			out.Blockers = append(out.Blockers, v.Name+" 仍被引用、使用或处于发布状态")
		}
		if p.Restore != 0 {
			old := snap.BeforeData[i]
			if old.ID != v.ID || old.Code != v.Code {
				return out, core.Conflict
			}
			out.after[i] = old
			out.Effects = append(out.Effects, fmt.Sprintf("%s · 将版本 %d 还原为新版本，启用=%t，归档=%t", v.Name, old.Revision, old.Active, old.Archived))
		} else {
			if v.Archived {
				out.Blockers = append(out.Blockers, v.Name+" 已归档")
			}
			if v.ID == p.Target {
				out.Effects = append(out.Effects, v.Name+" · 合并后停用，须人工复核")
			} else {
				if dest >= 0 {
					if e = mergeSkill(&out.after[dest], v); e != nil {
						_, reason := core.Public(e)
						out.Blockers = append(out.Blockers, reason)
					}
				}
				out.after[i].Active = false
				out.after[i].Archived = true
				out.after[i].MergedInto = p.Target
				out.Effects = append(out.Effects, fmt.Sprintf("%s · 归档，保留 %d 条运行记录", v.Name, out.Usage[i].Calls))
			}
		}
		out.after[i].Revision = v.Revision + 1
	}
	out.Token = tokenHash(core.JSON([]any{u.ID, u.Revision, p, out.before, out.after, out.Usage, out.Blockers}))
	return out, nil
}
func (a *App) batchPlan(r *request) (any, error) {
	var p skillChange
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return a.calculateImpact(r.DB, r.Actor, p.Selection)
}
func (a *App) batchApply(r *request) (any, error) {
	var p skillChange
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var snap skillBatch
	e := r.manage(func(tx *gorm.DB) error {
		plan, e := a.calculateImpact(tx, r.Actor, p.Selection)
		if e != nil {
			return e
		}
		if p.Token != plan.Token || len(plan.Blockers) > 0 {
			return core.Conflict
		}
		snap = skillBatch{OperatorID: r.Actor.ID, Action: plan.Action, Selection: p.Selection, BeforeData: plan.before, AfterDigest: tokenHash(core.JSON(plan.after))}
		if e = tx.Create(&snap).Error; e != nil {
			return e
		}
		for _, v := range plan.after {
			if !v.Archived {
				if e = validateSkill(&v); e != nil {
					return e
				}
				if e = v.Bundle.bind(tx); e != nil {
					return e
				}
				if e = a.checkBundle(r.Ctx(), v); e != nil {
					return e
				}
				if v.Kind == "tool" && v.Active {
					var t toolBinding
					if v.ToolID == nil || tx.Where("active").First(&t, *v.ToolID).Error != nil || !a.knownTool(t) {
						return core.Denied
					}
				}
			}
			if e = tx.Save(&v).Error; e != nil {
				return e
			}
		}
		return r.Audit(tx, "skill."+plan.Action, fmt.Sprintf("快照 #%d · %d 项", snap.ID, len(plan.after)))
	})
	return snap, e
}
