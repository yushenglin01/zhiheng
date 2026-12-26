package server

import (
	"context"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/store"
)

type healthCounts struct {
	DatabaseBytes int64 `json:"databaseBytes"`
	SnapshotBytes int64 `json:"snapshotBytes"`
	Sources       int   `json:"sources"`
	Published     int   `json:"published"`
	Publishing    int   `json:"publishing"`
	Pending       int   `json:"pending"`
	Retrying      int   `json:"retrying"`
	Done          int   `json:"done"`
	Failed        int   `json:"failed"`
	RefreshErrors int   `json:"refreshErrors"`
	Schema        int   `json:"schema"`
}

// No raw exception, URL, event payload, DSN or service token is exposed here.
func (a *App) operations(r *request) (any, error) {
	var c healthCounts
	if err := r.DB.Raw(`SELECT
  pg_database_size(current_database()) AS database_bytes,
  pg_total_relation_size('public.snapshots') AS snapshot_bytes,
  (SELECT count(*) FROM sources) AS sources,
  (SELECT count(*) FROM sources WHERE current_id>0) AS published,
  (SELECT count(*) FROM releases WHERE phase IN ('pending','building')) AS publishing,
  (SELECT count(*) FROM deliveries WHERE status IN ('queued','running')) AS pending,
  (SELECT count(*) FROM deliveries WHERE status='queued' AND retry_at IS NOT NULL) AS retrying,
  (SELECT count(*) FROM deliveries WHERE status='done' AND updated_at>=now()-interval '24 hours') AS done,
  (SELECT count(*) FROM deliveries WHERE status IN ('failed','denied') AND updated_at>=now()-interval '24 hours') AS failed,
  (SELECT count(*) FROM events WHERE outcome='failed' AND (action LIKE 'release.%' OR action='source.auto') AND created_at>=now()-interval '24 hours') AS refresh_errors,
  (SELECT count(*) FROM schema_versions) AS schema`).Scan(&c).Error; err != nil {
		return nil, err
	}
	var incidents []store.Event
	if err := r.DB.Where("outcome IN ('failed','denied') AND created_at>=now()-interval '24 hours'").Order("id desc").Limit(10).Find(&incidents).Error; err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.Ctx(), 3*time.Second)
	defer cancel()
	engine := a.Rill.Ping(ctx)
	tick := a.lastTick.Load()
	online := a.running.Load() && tick > 0 && time.Now().Unix()-tick <= 150
	ready := engine && online && a.ready.Load() && a.catalogReady(ctx)
	return obj{"version": config.Version, "buildRevision": config.BuildRevision(), "now": time.Now(), "engine": engine, "worker": online, "ready": ready,
		"lastTick": tick, "inFlight": len(a.querySlots), "slots": cap(a.querySlots), "waiting": len(a.queryQueue),
		"counts": c, "incidents": incidents}, nil
}
