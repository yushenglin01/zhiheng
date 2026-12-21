package server

import (
	"encoding/json"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// A card stores a scoped query definition. Results are re-evaluated through
// /query under the current account. Never persist or share a dashboard result.
type cardView struct {
	ID      int64      `json:"id"`
	Title   string     `json:"title"`
	Layout  string     `json:"layout"`
	Days    int        `json:"days"`
	Version int64      `json:"version"`
	Query   *core.Plan `json:"query,omitempty"`
}

func resolveCard(card store.Card, actor core.Actor, active store.Release, compatible bool) cardView {
	invalid := cardView{ID: card.ID, Title: "指标定义或权限已更新"}
	var plan core.Plan
	var spec core.Spec
	if !compatible || actor.ID != card.OwnerID || actor.Revision != card.Revision ||
		json.Unmarshal([]byte(card.Plan), &plan) != nil || plan.Source != card.SourceID ||
		json.Unmarshal([]byte(active.Spec), &spec) != nil {
		return invalid
	}
	if card.Days > 0 {
		end, e := time.Parse(time.DateOnly, active.EndDay)
		if e != nil {
			return invalid
		}
		plan.To = active.EndDay
		plan.From = end.AddDate(0, 0, 1-card.Days).Format(time.DateOnly)
	}
	if plan.Check(spec.Catalog(actor, card.SourceID)) != nil {
		return invalid
	}
	return cardView{ID: card.ID, Title: card.Title, Layout: card.Layout, Days: card.Days, Version: active.ID, Query: &plan}
}

func (a *App) cards(r *request) (any, error) {
	var list []struct {
		store.Card
		Version    int64
		Compatible bool
		Spec       string
		EndDay     string
	}
	err := r.DB.Table("cards c").
		Select("c.*, s.current_id AS version, active.spec=original.spec AS compatible, active.spec, active.end_day").
		Joins("JOIN sources s ON s.id=c.source_id JOIN releases original ON original.id=c.release_id JOIN releases active ON active.id=s.current_id").
		Where("c.owner_id=? AND c.revision=?", r.Actor.ID, r.Actor.Revision).Order("c.updated_at DESC,c.id DESC").Find(&list).Error
	if err != nil {
		return nil, err
	}
	result := make([]cardView, 0, len(list))
	for _, v := range list {
		result = append(result, resolveCard(v.Card, r.Actor, store.Release{ID: v.Version, Spec: v.Spec, EndDay: v.EndDay}, v.Compatible))
	}
	return result, nil
}

func (a *App) pin(r *request) (any, error) {
	var p struct {
		Title   string    `json:"title"`
		Layout  string    `json:"layout"`
		Plan    core.Plan `json:"query"`
		Version int64     `json:"version"`
		Rolling bool      `json:"rolling"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Title, 64) || (p.Layout != "chart" && p.Layout != "totals" && p.Layout != "table") || (p.Layout == "chart" && p.Plan.Group == "") {
		return nil, core.Bad("请填写卡片名称并选择匹配的图表类型")
	}
	card := store.Card{Title: p.Title, Layout: p.Layout, OwnerID: r.Actor.ID, Revision: r.Actor.Revision, Plan: core.JSON(p.Plan), SourceID: p.Plan.Source, ReleaseID: p.Version}
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		// Serialize inserts per account so concurrent clicks cannot exceed the limit.
		var owner store.User
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&owner, r.Actor.ID).Error; e != nil {
			return e
		}
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		var count int64
		if e := mine(tx, r.Actor).Model(&store.Card{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 12 {
			return core.Bad("看板已满，请先移除不需要的卡片")
		}
		v, e := loadActive(tx, p.Plan.Source, r.Actor)
		if e != nil {
			return e
		}
		if v.release.ID != p.Version {
			return core.Conflict
		}
		if e = p.Plan.Check(v.spec); e != nil {
			return e
		}
		if p.Rolling {
			x, _ := time.Parse(time.DateOnly, p.Plan.From)
			y, _ := time.Parse(time.DateOnly, p.Plan.To)
			card.Days = int(y.Sub(x)/(24*time.Hour)) + 1
		}
		if e = tx.Create(&card).Error; e != nil {
			return e
		}
		return r.Audit(tx, "card.add", fmt.Sprint(card.ID))
	})
	return obj{"id": card.ID}, err
}

func (a *App) changeCard(r *request) (any, error) {
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		q := mine(tx, r.Actor).Where("id=?", r.ID())
		action := "card.top"
		var res *gorm.DB
		if r.Request.Method == "DELETE" {
			res = q.Delete(&store.Card{})
			action = "card.remove"
		} else {
			res = q.Model(&store.Card{}).Update("updated_at", time.Now())
		}
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Missing
		}
		return r.Audit(tx, action, fmt.Sprint(r.ID()))
	})
	return obj{"ok": true}, err
}
