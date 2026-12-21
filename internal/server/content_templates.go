package server

import (
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/editorial"
	"zhiheng/internal/store"
)

type contentTemplate struct {
	ID        int64            `json:"id"`
	OwnerID   int64            `json:"-"`
	Dept      string           `json:"-"`
	Design    editorial.Design `json:"design" gorm:"serializer:json;type:jsonb"`
	Revision  int64            `json:"revision"`
	UpdatedAt time.Time        `json:"updatedAt"`
}

func (a *App) contentTemplates(r *request) (any, error) {
	u := r.Actor
	scope := func(tx *gorm.DB) *gorm.DB { return tx.Where("owner_id=? AND dept=?", u.ID, u.Dept) }
	if r.Request.Method == http.MethodGet {
		list := []contentTemplate{}
		if err := scope(r.DB).Order("updated_at DESC,id DESC").Limit(60).Find(&list).Error; err != nil {
			return nil, err
		}
		return list, store.Fresh(r.DB, u)
	}
	var in struct {
		Revision int64            `json:"revision"`
		Design   editorial.Design `json:"design"`
	}
	if err := r.BindJSON(&in); err != nil {
		return nil, err
	}
	remove := r.Request.Method == http.MethodDelete
	if !remove {
		if err := in.Design.Validate(); err != nil {
			return nil, err
		}
	}
	var item contentTemplate
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if err := store.Fresh(tx, u); err != nil {
			return err
		}
		op := "create"
		if r.Request.Method == http.MethodPost {
			if in.Revision != 0 {
				return core.Conflict
			}
			var count int64
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", fmt.Sprintf("editorial:%d", u.ID)).Error; err != nil {
				return err
			}
			if err := scope(tx).Model(&contentTemplate{}).Count(&count).Error; err != nil {
				return err
			}
			if count >= 60 {
				return core.Bad("最多保存 60 份个人模板，请先删除不用的模板")
			}
			item = contentTemplate{OwnerID: u.ID, Dept: u.Dept, Design: in.Design, Revision: 1}
			if err := tx.Create(&item).Error; err != nil {
				return err
			}
		} else {
			if err := scope(tx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, r.ID()).Error; err != nil {
				return err
			}
			if item.Revision != in.Revision {
				return core.Conflict
			}
			if remove {
				op = "remove"
				if err := tx.Delete(&item).Error; err != nil {
					return err
				}
			} else {
				op = "update"
				item.Design = in.Design
				item.Revision++
				if err := tx.Save(&item).Error; err != nil {
					return err
				}
			}
		}
		return r.Audit(tx, "content.template."+op, fmt.Sprintf("模板 #%d · 版本 %d", item.ID, item.Revision))
	})
	return item, err
}
