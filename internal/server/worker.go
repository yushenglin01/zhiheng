package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/access"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/data"
	"zhiheng/internal/store"
)

// One worker process owns the recoverable queue. Never run migrations or
// publish in HTTP request goroutines after the caller has disconnected.
func (a *App) Work(ctx context.Context) {
	if a.spaceID == 0 && a.spaces != nil {
		worker, stop := context.WithCancel(ctx)
		finished := make(chan struct{})
		go func() { defer close(finished); a.spaces.monitor(worker) }()
		defer func() { stop(); <-finished }()
	}
	for ctx.Err() == nil {
		err := a.workLeader(ctx)
		a.ready.Store(false)
		a.running.Store(false)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("queue or runtime not ready; retrying", "type", fmt.Sprintf("%T", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
func (a *App) workLeader(ctx context.Context) error {
	raw, e := a.DB.DB()
	if e != nil {
		return e
	}
	conn, e := raw.Conn(ctx)
	if e != nil {
		return e
	}
	defer conn.Close()
	var leader bool
	if e = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1::bigint)", a.workspaceLease()).Scan(&leader); e != nil || !leader {
		return e
	}
	defer conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1::bigint)", a.workspaceLease())
	if e = a.loadConnections(a.DB.WithContext(ctx)); e != nil {
		return e
	}
	a.running.Store(true)
	if !a.Rill.Ping(ctx) {
		return core.EngineDown
	}
	db := a.DB.WithContext(ctx)
	if e = db.Model(&store.Release{}).Where("phase='building'").Update("phase", "pending").Error; e != nil {
		return e
	}
	if e = db.Model(&store.Delivery{}).Where("status='running'").Update("status", "queued").Error; e != nil {
		return e
	}
	if e = a.restore(ctx); e != nil {
		return e
	}
	a.ready.Store(true)
	stop, err := a.startConsumers(ctx)
	if err != nil {
		return err
	}
	defer stop()
	a.lastTick.Store(time.Now().Unix())
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var counter int
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		if e = heartbeat(ctx, conn); e != nil {
			return e
		}
		a.lastTick.Store(time.Now().Unix())
		if counter%15 == 0 {
			if e = a.maintainWiki(db); e != nil {
				slog.Warn("wiki maintenance failed")
			}
			if e = a.dailyMemory(db); e != nil {
				slog.Warn("memory maintenance failed")
			}
			if e = a.expireRuns(db); e != nil {
				slog.Warn("run expiry check failed")
			}
			if !a.Rill.Ping(ctx) {
				return core.EngineDown
			}
			if counter > 0 {
				if e = a.restore(ctx); e != nil {
					return e
				}
				a.ready.Store(true)
			}
			if e = a.autoRefresh(ctx); e != nil {
				slog.Warn("scheduled refresh check failed")
			}
			if e = a.scheduleReports(ctx); e != nil {
				slog.Warn("scheduled reports check failed")
			}
		}
		if counter%2 == 0 {
			if e = a.publishContent(ctx); e != nil {
				slog.Warn("content schedule check failed", "type", fmt.Sprintf("%T", e))
			}
		}
		if counter%3600 == 0 {
			if e = db.Exec(`DELETE FROM content_images i WHERE i.created_at<now()-interval '24 hours' AND NOT EXISTS(SELECT 1 FROM content_illustrations x WHERE x.image_id=i.id)`).Error; e != nil {
				slog.Warn("content image retention failed")
			}
			db.Where("expires_at < now()").Delete(&store.Session{})
		}
		if e = a.nextPublish(ctx); e != nil {
			return e
		}
		if e = a.deliverNext(ctx); e != nil {
			return e
		}
		counter++
	}
}
func heartbeat(ctx context.Context, c *sql.Conn) error {
	var n int
	return c.QueryRowContext(ctx, "SELECT 1").Scan(&n)
}
func (a *App) catalogReady(ctx context.Context) bool {
	var ids []int64
	if err := a.DB.WithContext(ctx).Model(&store.Source{}).Where("current_id>0").Order("id").Pluck("current_id", &ids).Error; err != nil {
		return false
	}
	// Rill stores all instances in volatile storage. Check the first and
	// last restored entries in addition to the worker's verified lifecycle.
	if len(ids) == 0 {
		return !a.Cfg.Demo || a.spaceID != 0
	}
	return a.Rill.Exists(ctx, ids[0]) && (len(ids) < 2 || a.Rill.Exists(ctx, ids[len(ids)-1]))
}
func (a *App) restore(ctx context.Context) error {
	db := a.DB.WithContext(ctx)
	var ss []store.Source
	if e := db.Where("current_id>0").Find(&ss).Error; e != nil {
		return e
	}
	for _, s := range ss {
		a.lastTick.Store(time.Now().Unix())
		if a.Rill.Exists(ctx, s.CurrentID) {
			continue
		}
		a.ready.Store(false)
		var rel store.Release
		if e := db.First(&rel, s.CurrentID).Error; e != nil {
			return e
		}
		c, cancel := context.WithTimeout(ctx, 90*time.Second)
		e := a.build(c, rel, s)
		cancel()
		if e != nil {
			// A partial Rill instance must not be treated as usable on the next pass.
			if ctx.Err() == nil {
				_ = a.Rill.Drop(ctx, s.CurrentID)
			}
			slog.Warn("instance restore failed", "id", s.CurrentID)
			return e
		}
	}
	return nil
}
func (a *App) nextPublish(ctx context.Context) error {
	db := a.DB.WithContext(ctx)
	var x store.Release
	e := db.Transaction(func(tx *gorm.DB) error {
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("phase='pending'").Order("id").First(&x).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		return tx.Model(&x).Update("phase", "building").Error
	})
	if e != nil || x.ID == 0 {
		return e
	}
	var s store.Source
	var u store.User
	if e = db.First(&s, x.SourceID).Error; e != nil {
		return e
	}
	if e = db.First(&u, x.ActorID).Error; e != nil {
		return e
	}
	action := map[string]string{"publish": "data:metric:publish", "refresh": "data:source:refresh", "rollback": "data:metric:rollback"}[x.Kind]
	if access.Resolve(db, &u.Actor) != nil || !u.MayManage(s.ID, action) || u.Revision != x.ActorRevision {
		e = core.Denied
	}
	if e == nil {
		_, x.StartDay, x.EndDay, e = a.loadData(db, x)
	}
	if e == nil {
		c, cancel := context.WithTimeout(ctx, 90*time.Second)
		e = a.build(c, x, s)
		cancel()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	failed := e
	err := db.Transaction(func(tx *gorm.DB) error {
		var live store.Source
		if er := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&live, s.ID).Error; er != nil {
			return er
		}
		if live.CurrentID != x.PreviousID {
			failed = core.Conflict
		}
		if er := store.Fresh(tx, u.Actor); er != nil {
			failed = er
		}
		action := "success"
		if failed != nil {
			_, x.Detail = core.Public(failed)
			x.Phase = "failed"
			action = "failed"
		} else {
			x.Phase = "ready"
			live.CurrentID = x.ID
			live.SnapshotID = x.SnapshotID
			live.Revision++
			if er := tx.Save(&live).Error; er != nil {
				return er
			}
		}
		if er := tx.Save(&x).Error; er != nil {
			return er
		}
		return store.Audit(tx, u.Actor, "release."+x.Kind, fmt.Sprintf("%s · v%d", s.Name, x.ID), action, "worker")
	})
	if err != nil {
		return err
	}
	obsolete := x.PreviousID
	if failed != nil {
		obsolete = x.ID
		slog.Warn("release rejected", "id", x.ID, "reason", x.Detail)
	} else {
		slog.Info("release ready", "id", x.ID)
	}
	if obsolete > 0 {
		if e := a.Rill.Drop(ctx, obsolete); e != nil {
			slog.Warn("retiring inactive instance failed", "id", obsolete)
		}
	}
	return nil
}
func (a *App) autoRefresh(ctx context.Context) error {
	db := a.DB.WithContext(ctx)
	var s store.Source
	e := db.Where("refresh_minutes > 0 AND refresh_due<=now() AND current_id>0 AND kind IN ('postgres','mysql','mariadb','clickhouse')").Order("refresh_due").First(&s).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return nil
	}
	if e != nil {
		return e
	}
	next := time.Now().Add(time.Duration(s.RefreshMinutes) * time.Minute)
	rs := db.Model(&store.Source{}).Where("id=? AND revision=?", s.ID, s.Revision).Update("refresh_due", next)
	if rs.Error != nil || rs.RowsAffected == 0 {
		return rs.Error
	}
	var u store.User
	if e = db.First(&u, s.CreatedBy).Error; e != nil {
		return e
	}
	var active store.Release
	if e = db.First(&active, s.CurrentID).Error; e != nil {
		return e
	}
	var in data.Input
	var snap data.Snapshot
	if access.Resolve(db, &u.Actor) != nil || !u.MayManage(s.ID, "data:source:refresh") || u.MustChange {
		e = core.Denied
	} else if e = json.Unmarshal([]byte(s.Connection), &in); e == nil {
		snap, e = a.readSnapshot(ctx, in)
	}
	if e == nil && core.JSON(snap.Columns) != s.Columns {
		e = core.Bad("上游数据列发生变化")
	}
	if e != nil {
		_, detail := core.Public(e)
		return store.Audit(db, u.Actor, "source.auto", s.Name+" · "+detail, "failed", "worker")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		current, e := getSource(tx, s.ID, s.Revision)
		if e != nil {
			return e
		}
		ref, e := snapshot(tx, s.ID, snap)
		if e != nil {
			return e
		}
		now := time.Now()
		current.LastReadAt = &now
		if ref.ID == current.SnapshotID {
			if err := tx.Model(&current).UpdateColumn("last_read_at", now).Error; err != nil {
				return err
			}
			return store.Audit(tx, u.Actor, "source.auto", s.Name+" · 数据无变化", "success", "worker")
		}
		_, e = enqueue(tx, &current, u.Actor, active.Spec, ref.ID, "refresh")
		return e
	})
}
func today() string { return time.Now().In(config.Shanghai).Format(time.DateOnly) }
