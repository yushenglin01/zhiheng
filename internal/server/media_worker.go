package server

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/extensions"
	"zhiheng/internal/genmedia"
)

func (a *App) abortMedia(id int64) {
	if f, ok := a.mediaCancel.Load(id); ok {
		f.(context.CancelFunc)()
	}
}

const unclearMessage = "服务接收状态不明，请先核对内网生成记录。平台不会自动重发"

func endMedia(tx *gorm.DB, d *mediaJob, state, message string, out genmedia.Output) error {
	if err := tx.Where("media_id=?", d.ID).Delete(&mediaContent{}).Error; err != nil {
		return err
	}
	patch := obj{"state": state, "detail": message, "next_at": nil, "ended_at": time.Now(), "handle": "", "revision": gorm.Expr("revision+1"), "source_name": "", "size_bytes": 0, "mime": "", "filename": ""}
	if state == "succeeded" {
		if e := tx.Create(&mediaContent{d.ID, extensions.Digest(out.Body), out.Body}).Error; e != nil {
			return e
		}
		patch["mime"] = out.MIME
		patch["filename"] = fmt.Sprintf("zhiheng-%d.%s", d.ID, out.Ext)
		patch["size_bytes"] = len(out.Body)
	}
	if state == "removed" || state == "expired" {
		patch["prompt"] = ""
		patch["voice"] = ""
		patch["fingerprint"] = ""
		patch["service_stamp"] = ""
	}
	if state == "succeeded" || state == "failed" || state == "denied" {
		if e := queueNotice(tx, d.OwnerID, "media.finished", d.ID, state, ""); e != nil {
			return e
		}
	}
	return tx.Model(d).Updates(patch).Error
}
func recoverMedia(db *gorm.DB, start bool) error {
	return db.Transaction(func(tx *gorm.DB) error {
		q := tx.Where("state NOT IN ('expired','removed') AND expired_at<=now()")
		if start {
			q = q.Or("state='submitting'")
		} else {
			q = q.Or("state='submitting' AND submitted_at<now()-interval '4 minutes'")
		}
		var jobs []mediaJob
		if e := q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Order("id").Limit(128).Find(&jobs).Error; e != nil {
			return e
		}
		for i := range jobs {
			state, detail := "expired", ""
			if jobs[i].ExpiredAt.After(time.Now()) {
				state, detail = "uncertain", unclearMessage
			}
			if err := endMedia(tx, &jobs[i], state, detail, genmedia.Output{}); err != nil {
				return err
			}
		}
		return nil
	})
}
func (a *App) mediaLoop(ctx context.Context) {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	next := time.Now().Add(time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if !a.ready.Load() {
			continue
		}
		if time.Now().After(next) {
			if e := recoverMedia(a.DB.WithContext(ctx), false); e != nil {
				slog.Warn("media recovery failed", "type", fmt.Sprintf("%T", e))
			}
			next = time.Now().Add(time.Minute)
		}
		if len(a.Cfg.Services.Media) > 0 {
			if e := a.mediaOne(ctx); e != nil && ctx.Err() == nil {
				slog.Warn("media queue error", "type", fmt.Sprintf("%T", e))
			}
		}
	}
}
func (a *App) mediaAccess(tx *gorm.DB, d mediaJob) (config.MediaService, error) {
	u, e := flowUser(tx, d.OwnerID, d.OwnerRevision)
	if e != nil {
		return config.MediaService{}, e
	}
	return a.mediaScope(tx, u, d, "generate")
}
func (a *App) mediaOne(ctx context.Context) error {
	var d mediaJob
	var c config.MediaService
	var file []byte
	db := a.DB.WithContext(ctx)
	var ready bool
	e := db.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("state IN ('queued','polling') AND next_at<=now()").Order("next_at,id").First(&d).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		c, err = a.mediaAccess(tx, d)
		if err != nil {
			return endMedia(tx, &d, "denied", "账号、授权或服务配置已变更", genmedia.Output{})
		}
		now := time.Now()
		ready = true
		if d.State == "polling" {
			if d.SubmittedAt == nil || now.Sub(*d.SubmittedAt) > 30*time.Minute {
				ready = false
				return endMedia(tx, &d, "uncertain", "等待结果超过 30 分钟，请核对内网任务", genmedia.Output{})
			}
			return nil
		}
		if d.SourceName != "" {
			file, err = readAsset(tx, d.ID)
			if err != nil {
				ready = false
				return endMedia(tx, &d, "failed", "素材不可用", genmedia.Output{})
			}
		}
		return tx.Model(&d).Updates(obj{"state": "submitting", "next_at": nil, "submitted_at": now, "revision": gorm.Expr("revision+1")}).Error
	})
	if e != nil || !ready {
		return e
	}
	call, cancel := context.WithTimeout(ctx, 110*time.Second)
	a.mediaCancel.Store(d.ID, cancel)
	defer a.mediaCancel.Delete(d.ID)
	defer cancel()
	var live mediaJob
	if e = db.Where("state=?", d.State).First(&live, d.ID).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		return e
	}
	if _, err := a.mediaAccess(db, live); err != nil {
		return db.Transaction(func(tx *gorm.DB) error {
			var job mediaJob
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&job, d.ID).Error; err != nil {
				return err
			}
			if job.State != live.State || job.Revision != live.Revision {
				return nil
			}
			return endMedia(tx, &job, "denied", "账号、授权或服务配置已变更", genmedia.Output{})
		})
	}
	var out genmedia.Output
	var handle string
	if d.State == "polling" {
		out, e = genmedia.Poll(call, c, d.Handle)
	} else {
		out, handle, e = genmedia.Submit(call, c, genmedia.Input{Prompt: d.Prompt, Voice: d.Voice, ID: d.RequestID, Name: d.SourceName, File: file})
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var job mediaJob
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&job, d.ID).Error; err != nil {
			return err
		}
		if job.State != live.State || job.Revision != live.Revision {
			return nil
		}
		if _, err := a.mediaAccess(tx, job); err != nil {
			return endMedia(tx, &job, "denied", "账号、授权或服务配置已变更", genmedia.Output{})
		}
		switch {
		case errors.Is(e, genmedia.Unavailable):
			return tx.Model(&job).Update("next_at", time.Now().Add(3*time.Second)).Error
		case errors.Is(e, genmedia.Unclear):
			return endMedia(tx, &job, "uncertain", unclearMessage, genmedia.Output{})
		case errors.Is(e, genmedia.Invalid):
			return endMedia(tx, &job, "failed", "返回格式、大小或文件内容校验未通过", genmedia.Output{})
		case e != nil:
			return endMedia(tx, &job, "failed", "内网服务未完成创作，请核对服务配置", genmedia.Output{})
		case handle != "":
			return tx.Model(&job).Updates(obj{"state": "polling", "handle": handle, "next_at": time.Now().Add(2 * time.Second), "revision": gorm.Expr("revision+1")}).Error
		default:
			return endMedia(tx, &job, "succeeded", "", out)
		}
	})
}
