package server

import (
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

const (
	wikiJobs        = "wikiJobs"
	chatCreation    = "chatCreation"
	designAssistant = "designAssistant"
)

type featureRollout struct {
	Code      string    `gorm:"primaryKey" json:"code"`
	Mode      string    `json:"mode"`
	UserIDs   []int64   `gorm:"serializer:json;type:jsonb" json:"userIds"`
	BookIDs   []int64   `gorm:"serializer:json;type:jsonb" json:"bookIds"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// The rollout determines availability only. Resource, actor and action
// authorization remain mandatory, including for an allowlisted book.
func (v featureRollout) includes(user, book int64) bool {
	if user <= 0 || !slices.Contains([]string{wikiJobs, chatCreation, designAssistant}, v.Code) {
		return false
	}
	switch v.Mode {
	case "all":
		return true
	case "selected":
		return slices.Contains(v.UserIDs, user) || (v.Code == wikiJobs && book > 0 && slices.Contains(v.BookIDs, book))
	default:
		return false
	}
}

func rolloutFor(db *gorm.DB, code string, user, book int64) (bool, error) {
	var v featureRollout
	if e := db.Where("code=?", code).Take(&v).Error; e != nil {
		return false, e
	}
	return v.includes(user, book), nil
}
func requireFeature(db *gorm.DB, code string, user, book int64) error {
	ok, e := rolloutFor(db, code, user, book)
	if e != nil {
		return e
	}
	if !ok {
		return core.Fail(403, "当前功能尚未向此账号或知识库开放")
	}
	return nil
}

func myFeatures(db *gorm.DB, user int64) (map[string]bool, error) {
	var rows []featureRollout
	if e := db.Where("code IN ?", []string{chatCreation, designAssistant}).Find(&rows).Error; e != nil {
		return nil, e
	}
	out := map[string]bool{}
	for _, v := range rows {
		out[v.Code] = v.includes(user, 0)
	}
	return out, nil
}

func (a *App) rollouts(r *request) (any, error) {
	var rows []featureRollout
	if e := r.DB.Order("code").Find(&rows).Error; e != nil {
		return nil, e
	}
	return rows, store.Fresh(r.DB, r.Actor)
}

func validFeatureIDs(ids []int64) bool {
	if len(ids) > 200 {
		return false
	}
	slices.Sort(ids)
	for i, id := range ids {
		if id <= 0 || id > 9007199254740991 || i > 0 && id == ids[i-1] {
			return false
		}
	}
	return true
}
func (v featureRollout) valid() bool {
	n := len(v.UserIDs) + len(v.BookIDs)
	return (v.Code == wikiJobs || len(v.BookIDs) == 0) && validFeatureIDs(v.UserIDs) && validFeatureIDs(v.BookIDs) &&
		((v.Mode == "all" || v.Mode == "off") && n == 0 || v.Mode == "selected" && n > 0)
}
func (a *App) saveRollout(r *request) (any, error) {
	var p struct {
		Mode     string  `json:"mode"`
		UserIDs  []int64 `json:"userIds"`
		BookIDs  []int64 `json:"bookIds"`
		Revision int64   `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	next := featureRollout{Code: r.Param("code"), Mode: p.Mode, UserIDs: append([]int64{}, p.UserIDs...), BookIDs: append([]int64{}, p.BookIDs...)}
	if !next.valid() {
		return nil, core.Bad("请核对开放范围，限各 200 个不重复的有效编号")
	}
	e := r.manage(func(tx *gorm.DB) error {
		var current featureRollout
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code=?", next.Code).Take(&current).Error; e != nil {
			return e
		}
		if current.Revision != p.Revision {
			return core.Conflict
		}
		for _, q := range []struct {
			db  *gorm.DB
			ids []int64
		}{
			{tx.Model(&store.User{}).Where("active"), next.UserIDs},
			{tx.Model(&wikiBook{}), next.BookIDs},
		} {
			if len(q.ids) == 0 {
				continue
			}
			var n int64
			if e := q.db.Where("id IN ?", q.ids).Count(&n).Error; e != nil {
				return e
			}
			if n != int64(len(q.ids)) {
				return core.Bad("请核对本空间的有效账号和知识库编号")
			}
		}
		next.Revision = current.Revision + 1
		if err := tx.Save(&next).Error; err != nil {
			return err
		}
		return r.Audit(tx, "feature.rollout", fmt.Sprintf("%s v%d · %s → %s · %d 人 / %d 库", next.Code, next.Revision, current.Mode, next.Mode, len(next.UserIDs), len(next.BookIDs)))
	})
	return next, e
}
