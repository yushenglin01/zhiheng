package server

import (
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type spaceCheck struct {
	Name     string `json:"name"`
	Count    int64  `json:"count"`
	Blocking bool   `json:"blocking"`
}
type retirement struct {
	Checks   []spaceCheck `json:"checks"`
	Ready    bool         `json:"ready"`
	Revision int64        `json:"revision"`
}

var retirementRules = []struct {
	label, table, filter string
	blocks               bool
}{
	{"Wiki 知识库", "wiki_books", "", true},
	{"自动同步的数据源", "sources", "refresh_minutes>0", true},
	{"定时报表", "reports", "scheduled", true},
	{"报表投递", "deliveries", "status IN ('queued','running')", true},
	{"已启用的触发器", "ai_triggers", "enabled AND NOT archived", true},
	{"运行或待批的员工任务", "ai_runs", "state IN ('queued','pending','running')", true},
	{"已启用的流程", "ai_flows", "enabled", true},
	{"未结束的流程", "ai_flow_runs", "state IN ('queued','running','review','delivering')", true},
	{"未结束的协作任务", "ai_boards", "next_at IS NOT NULL", true},
	{"生成中的作品", "ai_media", "state IN ('queued','submitting','polling')", true},
	{"待审或排期稿件", "content_posts", "state IN ('pending','scheduled')", true},
	{"已启用的订阅", "dev_subscriptions", "enabled", true},
	{"等待通知", "dev_outbox", "state IN ('queued','sending')", true},
	{"保留的文档", "documents", "", false},
	{"保留的数据源", "sources", "", false},
	{"保留的稿件", "content_posts", "", false},
}

func ownedSpace(tx *gorm.DB, r *request, retired, lock bool) (space, error) {
	var v space
	q := tx
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&v, r.ID()).Error; err != nil {
		return v, err
	}
	if (v.RetiredAt != nil) != retired {
		return v, core.Missing
	}
	if v.OwnerID != r.Actor.ID || v.ID == 0 {
		return v, core.Denied
	}
	var n int64
	if e := tx.Model(&seat{}).Where("space_id=? AND user_id=? AND seat='owner' AND enabled", v.ID, r.Actor.ID).Count(&n).Error; e != nil {
		return v, e
	}
	if n != 1 {
		return v, core.Denied
	}
	return v, nil
}
func dependencyCounts(tx *gorm.DB, v space, lock bool) (retirement, error) {
	result := retirement{Checks: []spaceCheck{}, Revision: v.Revision, Ready: !v.Enabled}
	if !store.PreparedSpace(tx, v.ID) {
		return result, core.EngineDown
	}
	if v.Enabled {
		result.Checks = append(result.Checks, spaceCheck{"空间尚未停用", 1, true})
	}
	if lock {
		var idle bool
		if e := tx.Raw("SELECT pg_try_advisory_xact_lock(?::bigint)", spaceWorkerLease(v.ID)).Scan(&idle).Error; e != nil {
			return result, e
		}
		if !idle {
			return result, core.Fail(409, "后台任务仍在退出，请稍后重新检查")
		}
	}
	// Table and schema names come from closed server lists. Read only counts,
	// never expose other members' titles or material in the control plane.
	for _, rule := range retirementRules {
		var n int64
		table := store.SpaceSchema(v.ID) + "." + rule.table
		if lock {
			if e := tx.Exec("LOCK TABLE " + table + " IN SHARE MODE NOWAIT").Error; e != nil {
				return result, core.Fail(409, "仍有写入或数据结构未就绪，请稍后重新检查")
			}
		}
		q := tx.Table(table)
		if rule.filter != "" {
			q = q.Where(rule.filter)
		}
		if e := q.Count(&n).Error; e != nil {
			return result, e
		}
		if n > 0 {
			result.Checks = append(result.Checks, spaceCheck{rule.label, n, rule.blocks})
			if rule.blocks {
				result.Ready = false
			}
		}
	}
	return result, nil
}
func (a *App) spaceRetirement(r *request) (any, error) {
	if e := spaceIdentity(r); e != nil {
		return nil, e
	}
	var out retirement
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		v, err := ownedSpace(tx, r, false, false)
		if err != nil {
			return err
		}
		out, err = dependencyCounts(tx, v, false)
		if err != nil {
			return err
		}
		return store.Fresh(tx, r.Actor)
	})
	return out, err
}

// Retire from the interactive directory. Preserve the schema, namespace ID,
// access history and membership, even after a backup and restore.
func (a *App) retireSpace(recovering bool) endpoint {
	return func(r *request) (any, error) {
		if e := spaceIdentity(r); e != nil {
			return nil, e
		}
		var p struct {
			Revision int64  `json:"revision"`
			Name     string `json:"name"`
			Confirm  bool   `json:"confirm"`
		}
		if e := r.BindJSON(&p); e != nil {
			return nil, e
		}
		if !p.Confirm {
			return nil, core.Bad("请确认保留数据和空间编号")
		}
		var v space
		err := r.manage(func(tx *gorm.DB) error {
			var err error
			v, err = ownedSpace(tx, r, recovering, true)
			if err != nil {
				return err
			}
			if p.Revision != v.Revision || v.Name != p.Name || v.Enabled {
				return core.Conflict
			}
			action := "retire"
			if recovering {
				action = "recover"
				v.RetiredAt = nil
			} else {
				check, e := dependencyCounts(tx, v, true)
				if e != nil {
					return e
				}
				if !check.Ready {
					return core.Fail(409, "空间仍有依赖，请先完成迁移或停用关联任务")
				}
				now := time.Now().UTC()
				v.RetiredAt = &now
			}
			if err := store.UseSpace(tx, v.ID); err != nil {
				return err
			}
			if err := r.Audit(tx, "workspace."+action, fmt.Sprint(v.ID)); err != nil {
				return err
			}
			if err := store.UseDefault(tx); err != nil {
				return err
			}
			return saveSpace(tx, r, &v, action)
		})
		if err == nil {
			a.spaces.closeSpace(v.ID)
		}
		return v, err
	}
}
