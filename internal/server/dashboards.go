package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// Do not persist results. Newly authorized snapshots with an identical release
// definition may advance together. A change to a formula, unit, dimension or
// audience invalidates the definition rather than reusing its previous label.
type personalDashboard struct {
	ID, OwnerID, Revision, Generation int64
	Definition                        string
	Rolling                           bool
	CreatedAt, UpdatedAt              time.Time
}

func (personalDashboard) TableName() string { return "analytics_dashboards" }

type dashboardEntry struct {
	ID         int64           `json:"id"`
	Generation int64           `json:"generation"`
	Title      string          `json:"title"`
	Rolling    bool            `json:"rolling"`
	UpdatedAt  time.Time       `json:"updatedAt"`
	Plan       *analytics.Plan `json:"plan,omitempty"`
	Count      int             `json:"count"`
	Invalid    bool            `json:"invalid,omitempty"`
}

func dashboardEntryFor(r *request, row personalDashboard, p analytics.Plan, catalog dashboardCatalog, detail bool) (dashboardEntry, error) {
	item := dashboardEntry{ID: row.ID, Generation: row.Generation, Rolling: row.Rolling, UpdatedAt: row.UpdatedAt}
	u, e := dashboardActor(r, "bi:card:view", len(p.Sources) > 1)
	if e != nil {
		return item, e
	}
	p, ss, e := resolveDashboard(u, row, p, catalog)
	if e != nil {
		return item, e
	}
	if detail {
		item.Plan = &p
		if e = freshDashboard(r.DB, u, ss); e != nil {
			return item, e
		}
	}
	item.Title, item.Count = p.Title, len(ss)
	return item, nil
}

func resolveDashboard(u core.Actor, row personalDashboard, p analytics.Plan, catalog dashboardCatalog) (analytics.Plan, []analytics.Source, error) {
	ss, vs, e := catalog.resolve(u, p.Sources, true)
	if e != nil {
		return p, nil, e
	}
	p.Sources = make([]analytics.Ref, len(ss))
	for i, s := range ss {
		p.Sources[i] = s.Ref
	}
	if row.Rolling {
		days := p.Days()
		_, end := analytics.CommonRange(ss)
		last, e := time.Parse(time.DateOnly, end)
		if e != nil || days < 1 || days > 366 {
			return p, nil, core.Conflict
		}
		p.From, p.To = last.AddDate(0, 0, 1-days).Format(time.DateOnly), end
	}
	bound, e := analytics.Bind(p, ss)
	if e != nil {
		return p, nil, e
	}
	if _, e = scopeDashboard(bound, vs, u); e != nil {
		return p, nil, e
	}
	return p, ss, nil
}
func (a *App) dashboards(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	rows := []personalDashboard{}
	if e := mine(r.DB, r.Actor).Order("updated_at DESC,id DESC").Limit(20).Find(&rows).Error; e != nil {
		return nil, e
	}
	items := []dashboardEntry{}
	plans := make([]analytics.Plan, len(rows))
	var refs []analytics.Ref
	for i, row := range rows {
		if err := json.Unmarshal([]byte(row.Definition), &plans[i]); err != nil || len(plans[i].Sources) > 4 {
			plans[i] = analytics.Plan{}
			continue
		}
		refs = append(refs, plans[i].Sources...)
	}
	catalog, e := readDashboardCatalog(r.DB, refs)
	if e != nil {
		return nil, e
	}
	for i, row := range rows {
		v, e := dashboardEntryFor(r, row, plans[i], catalog, false)
		if e != nil {
			var expected *core.Err
			if !errors.As(e, &expected) && !errors.Is(e, gorm.ErrRecordNotFound) {
				return nil, e
			}
			v = dashboardEntry{ID: row.ID, Generation: row.Generation, UpdatedAt: row.UpdatedAt, Invalid: true}
		}
		items = append(items, v)
	}
	if len(catalog) == 0 {
		return items, store.Fresh(r.DB, r.Actor)
	}
	checked := make([]analytics.Source, 0, len(catalog))
	for _, meta := range catalog {
		checked = append(checked, analytics.Source{Ref: analytics.Ref{ID: meta.SourceID, Version: meta.CurrentID}})
	}
	return items, freshDashboard(r.DB, r.Actor, checked)
}
func (a *App) openDashboard(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var row personalDashboard
	if e := mine(r.DB, r.Actor).First(&row, r.ID()).Error; e != nil {
		return nil, e
	}
	var p analytics.Plan
	if e := json.Unmarshal([]byte(row.Definition), &p); e != nil || len(p.Sources) > 4 {
		return nil, core.Conflict
	}
	catalog, e := readDashboardCatalog(r.DB, p.Sources)
	if e != nil {
		return nil, e
	}
	return dashboardEntryFor(r, row, p, catalog, true)
}

func (a *App) saveDashboard(r *request) (any, error) {
	var req struct {
		Plan       analytics.Plan `json:"plan"`
		Rolling    bool           `json:"rolling"`
		Generation int64          `json:"generation"`
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	update := r.Request.Method == http.MethodPut
	code := "bi:card:create"
	if update {
		code = "bi:card:update"
	}
	u, e := dashboardActor(r, code, len(req.Plan.Sources) > 1)
	if e != nil {
		return nil, e
	}
	if !update && req.Generation != 0 || update && (req.Generation <= 0 || r.ID() <= 0) {
		return nil, core.Conflict
	}
	if update {
		var old personalDashboard
		if e = mine(r.DB, u).First(&old, r.ID()).Error; e != nil {
			return nil, e
		}
		if old.Generation != req.Generation {
			return nil, core.Conflict
		}
	}
	// Saving a rolling window may move the date range. Validate the exact
	// initial window that will be used on opening the saved definition.
	if req.Rolling {
		sources, _, err := dashboardSources(r.DB, u, req.Plan.Sources)
		if err != nil {
			return nil, err
		}
		if _, err = analytics.Bind(req.Plan, sources); err != nil {
			return nil, err
		}
		_, end := analytics.CommonRange(sources)
		last, err := time.Parse(time.DateOnly, end)
		if err != nil {
			return nil, core.Conflict
		}
		req.Plan.From, req.Plan.To = last.AddDate(0, 0, 1-req.Plan.Days()).Format(time.DateOnly), end
	}
	data, e := a.evaluateDashboard(r, u, req.Plan)
	if e != nil {
		return nil, e
	}
	row := personalDashboard{OwnerID: u.ID, Revision: u.Revision, Generation: 1, Definition: core.JSON(req.Plan), Rolling: req.Rolling}
	e = r.DB.Transaction(func(tx *gorm.DB) error {
		var owner store.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&owner, u.ID).Error; err != nil {
			return err
		}
		if err := freshDashboard(tx, u, data.Sources); err != nil {
			return err
		}
		if update {
			row.ID = r.ID()
			row.Generation = req.Generation + 1
			res := mine(tx, u).Model(&personalDashboard{}).Where("id=? AND generation=?", row.ID, req.Generation).Updates(map[string]any{"definition": row.Definition, "rolling": row.Rolling, "generation": row.Generation, "updated_at": time.Now()})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return core.Conflict
			}
			// An edited definition needs explicit review before it can
			// generate another task, even if metric keys stayed the same.
			if err := tx.Model(&monitor{}).Where("dashboard_id=?", row.ID).Updates(obj{
				"enabled": false, "lease_until": nil, "version": gorm.Expr("version + 1"),
			}).Error; err != nil {
				return err
			}
		} else {
			var count int64
			if err := mine(tx, u).Model(&personalDashboard{}).Count(&count).Error; err != nil {
				return err
			}
			if count >= 20 {
				return core.Bad("个人智能看板已达 20 份，请先移除不需要的看板")
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return r.Audit(tx, "dashboard.save", fmt.Sprintf("%d · v%d · %d 个来源", row.ID, row.Generation, len(req.Plan.Sources)))
	})
	return obj{"id": row.ID, "generation": row.Generation}, e
}

func (a *App) removeDashboard(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var req struct {
		Generation int64 `json:"generation"`
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if req.Generation < 1 {
		return nil, core.Conflict
	}
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		if err := store.Fresh(tx, r.Actor); err != nil {
			return err
		}
		res := mine(tx, r.Actor).Where("id=? AND generation=?", r.ID(), req.Generation).Delete(&personalDashboard{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "dashboard.remove", fmt.Sprint(r.ID()))
	})
	return obj{"ok": true}, e
}
