package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"time"
	"zhiheng/internal/channels"
	"zhiheng/internal/core"
	"zhiheng/internal/dispatch"
	"zhiheng/internal/store"
	"zhiheng/sdk/relay"
)

func (a *App) hasChannels() bool {
	for _, c := range a.Cfg.Services.Channels {
		if c.SpaceID == a.spaceID {
			return true
		}
	}
	return false
}
func (a *App) channelLoop(ctx context.Context) {
	progress := false
	for _, c := range a.Cfg.Services.Channels {
		if c.Native != nil && c.Network == "feishu" && c.SpaceID == a.spaceID {
			progress = true
		}
	}
	t := time.NewTicker(750 * time.Millisecond)
	defer t.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !a.ready.Load() {
			continue
		}
		if progress {
			a.stageNext(ctx)
		}
		for i := 0; i < 8 && ctx.Err() == nil; i++ {
			found, e := a.replyNext(ctx)
			if e != nil && ctx.Err() == nil {
				slog.Warn("channel delivery", "type", fmt.Sprintf("%T", e))
			}
			if !found || e != nil {
				break
			}
		}
	}
}
func (a *App) replyNext(ctx context.Context) (bool, error) {
	db := a.DB.WithContext(ctx)
	var m imMessage
	e := db.Transaction(func(tx *gorm.DB) error {
		q := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where(`state IN ('waiting','queued','sending') AND next_at<=now()
 AND (state<>'waiting' OR EXISTS (SELECT 1 FROM ai_runs r WHERE r.id=im_messages.run_id AND r.state NOT IN ('queued','pending','running')))`)
		if e := q.Order("next_at,id").Take(&m).Error; e != nil {
			return e
		}
		m.Attempts++
		return tx.Model(&m).Updates(obj{"attempts": m.Attempts, "state": "sending", "next_at": time.Now().Add(2 * time.Minute)}).Error
	})
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	job, stop := context.WithTimeout(ctx, 70*time.Second)
	defer stop()
	code, err := a.reply(job, m)
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	state, delay := dispatch.Outcome(code, m.Attempts)
	if err != nil {
		if businessFailure(err) || errors.Is(err, gorm.ErrRecordNotFound) {
			state = "blocked"
		} else {
			state = "failed"
		}
	}
	e = db.Model(&imMessage{}).Where("id=? AND state='sending' AND attempts=?", m.ID, m.Attempts).Updates(obj{"state": state, "next_at": time.Now().Add(delay), "http_code": code}).Error
	return true, e
}
func (a *App) reply(ctx context.Context, m imMessage) (int, error) {
	db := a.DB.WithContext(ctx)
	if time.Since(m.CreatedAt) > 24*time.Hour {
		return 0, core.Denied
	}
	var l imLink
	if e := db.Where("alias=? AND enabled AND bound_at IS NOT NULL", m.Alias).First(&l, m.LinkID).Error; e != nil {
		return 0, e
	}
	u, e := flowUser(db, l.OwnerID, l.OwnerRevision)
	if e != nil {
		return 0, e
	}
	if _, e := a.channelActor(u, l); e != nil {
		return 0, e
	}
	text := "知衡私聊已连接。请直接发送单行问题。"
	var card *relay.Card
	switch m.Topic {
	case "help":
		text = "发送 /new 开始新对话，/model 加编号可选择员工获准的文本模型。"
	case "reset":
		text = "已恢复默认模型并开始新对话。"
	case "model":
		text = "已选择模型，下一条消息使用新对话。"
	case "report", "review":
		card, text, e = a.deliveryCard(db, u, l, m)
		if e != nil {
			return 0, e
		}
	}
	if m.RunID != nil {
		var d AgentRun
		if e := db.Where("user_id=? AND user_revision=? AND agent_id=? AND skill_id=?", l.OwnerID, l.OwnerRevision, l.AgentID, l.SkillID).First(&d, *m.RunID).Error; e != nil {
			return 0, e
		}
		if d.Delegation != linkCode && d.Delegation != answerCode || l.Answer != (d.Delegation == answerCode) {
			return 0, core.Denied
		}
		_, who, e := a.authorizeRun(db, u, d)
		if e != nil {
			return 0, e
		}
		text = fmt.Sprintf("知衡任务 %d 未完成，请登录平台查看运行记录。", d.ID)
		if d.State == "succeeded" {
			text = fmt.Sprintf("知衡任务 %d 已完成，请登录平台查看结果。", d.ID)
			if l.Answer {
				var result aiAnswer
				if json.Unmarshal([]byte(d.Output), &result) != nil {
					return 0, core.Conflict
				}
				if e := a.verifyAnswer(ctx, db, who, d, result); e != nil {
					return 0, e
				}
				text = result.Text
				if result.Evidence != nil {
					for _, quote := range result.Evidence.Quotes {
						text += "\n" + quote.Text
					}
				}
			}
		}
	}
	var n int64
	if e := db.Model(&imLink{}).Where("id=? AND enabled AND remote_user=? AND stamp=?", l.ID, l.RemoteUser, l.Stamp).Count(&n).Error; e != nil {
		return 0, e
	}
	if n != 1 {
		return 0, core.Denied
	}
	if e := store.Fresh(db, u); e != nil {
		return 0, e
	}
	c := a.Cfg.Services.Channels[l.Alias]
	data, e := channels.Encode(c, l.RemoteUser, text)
	if e != nil {
		return 0, e
	}
	if card != nil {
		var payload relay.Reply
		if e = json.Unmarshal(data, &payload); e != nil {
			return 0, e
		}
		payload.Card = card
		data, e = json.Marshal(payload)
		if e != nil {
			return 0, e
		}
	}
	id := "msg_" + tokenHash(fmt.Sprintf("im/%d/%d/%s/%s", a.spaceID, m.ID, l.Alias, m.EventKey))[:32]
	if c.Native != nil {
		n, e := a.bot(l.Alias)
		if e != nil {
			return 0, e
		}
		if card != nil {
			return 0, core.Denied
		}
		if l.Progress && m.RunID != nil {
			e = a.finishCard(ctx, n, l, u, m, text)
		} else {
			e = n.Deliver(ctx, data, id)
		}
		if e != nil {
			return 0, e
		}
		return 200, nil
	}
	return dispatch.Send(ctx, c.Endpoint, c.OutKey(), id, data), nil
}
