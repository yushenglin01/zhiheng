package server

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/editorial"
	"zhiheng/internal/store"
)

func editorialCheck(tx *gorm.DB, u core.Actor, s editorial.Story, id int64) (editorial.Report, error) {
	policy, e := contentStyle(tx, 0)
	if e != nil {
		return editorial.Report{}, e
	}
	own, e := contentStyle(tx, u.ID)
	if e != nil {
		return editorial.Report{}, e
	}
	out := s.Check(policy.Style.Avoid, own.Style.Avoid)
	// Only compare against this author. A private draft must not act as an
	// existence oracle for another author's titles.
	var matches int64
	if e := tx.Model(&contentPost{}).Where("owner_id=? AND dept=? AND id<>? AND title_key=? AND (state IN ('pending','scheduled') OR (state='published' AND published_at>now()-interval '30 days'))", u.ID, u.Dept, id, editorial.Key(s.Title)).Count(&matches).Error; e != nil {
		return out, e
	}
	if matches > 0 {
		out.Blocks = append(out.Blocks, "本人已有同名待审、排期或近 30 天已发布稿件，请核对选题")
	}
	return out, nil
}
func (a *App) checkStory(r *request) (any, error) {
	var in struct {
		ID   int64           `json:"id"`
		Spec editorial.Story `json:"spec"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if e := in.Spec.Clean(); e != nil {
		return nil, e
	}
	if _, e := contentDocs(r.DB, r.Actor, in.Spec.Sources, true); e != nil {
		return nil, e
	}
	if _, e := postImages(r.DB, r.Actor.ID, in.Spec, false); e != nil {
		return nil, e
	}
	return editorialCheck(r.DB, r.Actor, in.Spec, in.ID)
}
func (p *contentPost) ready(tx *gorm.DB, author core.Actor) error {
	if !p.owner(author) || !author.Can("ai:content:submit") || p.Audience == "workspace" && !author.Can("ai:content:workspace") || p.ScheduledAt != nil && !author.Can("ai:content:schedule") {
		return core.Denied
	}
	if e := store.Fresh(tx, author); e != nil {
		return e
	}
	if e := p.Spec.Clean(); e != nil {
		return e
	}
	if _, e := contentDocs(tx, author, p.Spec.Sources, true); e != nil {
		return e
	}
	if _, e := postImages(tx, author.ID, p.Spec, false); e != nil {
		return e
	}
	report, e := editorialCheck(tx, author, p.Spec, p.ID)
	if e != nil {
		return e
	}
	if len(report.Blocks) != 0 {
		return core.Bad(report.Blocks[0])
	}
	return nil
}

func (p *contentPost) revalidate(tx *gorm.DB, reviewer core.Actor) error {
	if !p.mayReview(reviewer) {
		return core.Denied
	}
	if e := store.Fresh(tx, reviewer); e != nil {
		return e
	}
	owner, e := flowUser(tx, p.OwnerID, p.OwnerRevision)
	if e != nil {
		return e
	}
	if e = p.ready(tx, owner); e != nil {
		if businessFailure(e) {
			return core.Fail(409, "作者权限、素材或稿件检查发生变化，请退回修订")
		}
		return e
	}
	_, e = contentDocs(tx, reviewer, p.Spec.Sources, true)
	return e
}

func (a *App) postAction(action string) endpoint {
	return func(r *request) (any, error) {
		var in struct {
			Revision int64      `json:"revision"`
			At       *time.Time `json:"at"`
			Note     string     `json:"note"`
			Version  int64      `json:"version"`
		}
		if e := r.BindJSON(&in); e != nil {
			return nil, e
		}
		if in.Revision < 1 || in.At != nil && action != "submit" || in.Version != 0 && action != "restore" || in.Note != "" && !core.Text(in.Note, 240) || action == "reject" && in.Note == "" {
			return nil, core.Bad("请核对版本、时间和操作意见，退回需要填写原因")
		}
		u := r.Actor
		var p contentPost
		e := r.manage(func(tx *gorm.DB) error {
			var e error
			if p, e = readContent(tx, r.ID(), in.Revision, true); e != nil {
				return e
			}
			if !p.visible(u) {
				return core.Missing
			}
			if !p.owner(u) && (action == "approve" || action == "reject" || action == "withdraw") {
				if !p.mayReview(u) {
					return core.Denied
				}
				if _, e := contentDocs(tx, u, p.Spec.Sources, action == "approve"); e != nil {
					return e
				}
			} else if !p.owner(u) {
				return core.Denied
			}
			now := time.Now()
			switch action {
			case "submit":
				if !p.owner(u) || !p.editable() {
					return core.Conflict
				}
				if in.At != nil && (!in.At.After(now) || in.At.After(now.AddDate(1, 0, 0))) {
					return core.Bad("发布时间应在未来一年内")
				}
				p.reset()
				p.ScheduledAt = in.At
				if e = p.ready(tx, u); e != nil {
					return e
				}
				p.OwnerRevision = u.Revision
				p.State = "pending"
			case "approve", "reject":
				if p.State != "pending" {
					return core.Conflict
				}
				if !p.mayReview(u) {
					return core.Denied
				}
				p.ReviewerID = &u.ID
				p.ReviewerRevision = u.Revision
				if action == "reject" {
					p.State = "rejected"
					p.ScheduledAt = nil
					break
				}
				if e = p.revalidate(tx, u); e != nil {
					return e
				}
				if p.ScheduledAt == nil {
					p.State = "published"
					p.PublishedAt = &now
				} else {
					if !p.ScheduledAt.After(now) {
						return core.Fail(409, "计划时间已过，请退回作者重新排期")
					}
					p.State = "scheduled"
				}
			case "withdraw":
				if p.owner(u) && !u.Can("ai:content:submit") {
					return core.Denied
				}
				if !slices.Contains([]string{"pending", "scheduled", "published"}, p.State) {
					return core.Conflict
				}
				if !p.owner(u) && p.State == "pending" {
					return core.Denied
				}
				p.reset()
				p.State = "withdrawn"
			case "archive":
				if !p.owner(u) || !p.editable() {
					return core.Conflict
				}
				p.State = "archived"
			case "restore":
				if !p.owner(u) || !p.editable() && p.State != "archived" || in.Version < 1 {
					return core.Conflict
				}
				var v contentVersion
				if e = tx.Where("post_id=? AND revision=?", p.ID, in.Version).Take(&v).Error; e != nil {
					return e
				}
				if v.Spec.Audience == "workspace" && !u.Can("ai:content:workspace") {
					return core.Denied
				}
				if _, e = contentDocs(tx, u, v.Spec.Sources, true); e != nil {
					return e
				}
				if _, e = postImages(tx, u.ID, v.Spec, false); e != nil {
					return e
				}
				p.Spec = v.Spec
				p.reset()
				p.OwnerRevision = u.Revision
			default:
				return core.Missing
			}
			p.Detail = in.Note
			return p.record(tx, u, action, r.RID)
		})
		return p, e
	}
}

// Publishing only changes visibility inside this workspace. The authorized
// reviewer, author, source revisions and active vocabulary are checked again
// under the administration lock before the due row is made visible.
func (a *App) publishContent(ctx context.Context) error {
	db := a.DB.WithContext(ctx)
	var n int64
	if e := db.Model(&contentPost{}).Where("state='scheduled' AND scheduled_at<=now()").Limit(1).Select("count(*)").Count(&n).Error; e != nil || n == 0 {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338111)").Error; e != nil {
			return e
		}
		var rows []contentPost
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("state='scheduled' AND scheduled_at<=now()").Order("scheduled_at,id").Limit(8).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			p := &rows[i]
			reviewer, e := flowUser(tx, idValue(p.ReviewerID), p.ReviewerRevision)
			if e == nil {
				e = p.revalidate(tx, reviewer)
			}
			op := "publish"
			if e != nil {
				if !businessFailure(e) && !errors.Is(e, gorm.ErrRecordNotFound) {
					return e
				}
				p.State = "blocked"
				p.Detail = "发布条件发生变化，请重新核对权限、来源与内容规则"
				op = "block"
				reviewer = core.Actor{ID: p.OwnerID, Name: "排期检查"}
			} else {
				now := time.Now()
				p.State = "published"
				p.PublishedAt = &now
			}
			if e := p.record(tx, reviewer, op, config.Random(8)); e != nil {
				return e
			}
		}
		return nil
	})
}
