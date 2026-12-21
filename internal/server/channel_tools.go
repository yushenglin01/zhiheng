package server

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"zhiheng/internal/channels"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type botAction struct {
	Action   string    `json:"action"`
	Name     string    `json:"name"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Revision int64     `json:"revision"`
	Text     string    `json:"text"`
	Ticket   string    `json:"ticket"`
	MediaID  int64     `json:"mediaId"`
	Confirm  bool      `json:"confirm"`
}

func (a *App) feishuTools(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var p botAction
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !a.limiter.Take("bot-tools:"+r.Actor.Login, 36, time.Minute) {
		return nil, core.Fail(429, "操作过于频繁，请稍后再试")
	}
	l, n, e := a.allowedBot(r.DB, r.Actor, r.ID())
	if e != nil {
		return nil, e
	}
	c := a.Cfg.Services.Channels[l.Alias]
	if c.Network != "feishu" || c.Native == nil {
		return nil, core.Denied
	}
	opts := a.botOptions(l.Alias, c, r.Actor)
	ctx, cancel := context.WithTimeout(r.Ctx(), 30*time.Second)
	defer cancel()
	refresh := func(tx *gorm.DB) error {
		_, _, e := a.allowedBot(tx, r.Actor, l.ID)
		return e
	}
	audit := func(tx *gorm.DB, action string) error {
		return r.Audit(tx, "im.feishu."+action, fmt.Sprintf("%s · 绑定 #%d · %s", l.Alias, l.ID, tokenHash(p.Name)[:12]))
	}
	var out any
	switch p.Action {
	case "calendar":
		if !slices.Contains(opts.Calendars, p.Name) {
			return nil, core.Denied
		}
		if p.From.IsZero() || p.To.IsZero() {
			return nil, core.Bad("请选择日期范围")
		}
		out, e = n.Calendar(ctx, p.Name, p.From, p.To)
	case "read":
		if !slices.Contains(opts.Documents, p.Name) {
			return nil, core.Denied
		}
		out, e = n.Document(ctx, p.Name, true)
	case "preview", "append":
		if !slices.Contains(opts.Writable, p.Name) {
			return nil, core.Denied
		}
		p.Text = strings.TrimSpace(p.Text)
		if p.Revision < 1 || p.Text == "" || utf8.RuneCountInString(p.Text) > 1500 || strings.IndexFunc(p.Text, func(ch rune) bool { return unicode.IsControl(ch) && ch != '\n' && ch != '\t' }) >= 0 {
			return nil, core.Bad("请先读取文档，再填写 1 到 1500 字的纯文本")
		}
		fingerprint := tokenHash(core.JSON([]any{r.Actor.ID, r.Actor.Revision, l.ID, l.Stamp, p.Name, p.Revision, p.Text}))
		if p.Action == "preview" {
			doc, e := n.Document(ctx, p.Name, false)
			if e != nil {
				return nil, botError(e)
			}
			if doc.Rev != p.Revision {
				return nil, core.Conflict
			}
			ticket := config.Random(32)
			until := time.Now().Add(3 * time.Minute)
			e = r.manage(func(tx *gorm.DB) error {
				if e := refresh(tx); e != nil {
					return e
				}
				if e := tx.Exec("DELETE FROM im_doc_tickets WHERE expires_at<=now() OR link_id=?", l.ID).Error; e != nil {
					return e
				}
				if e := tx.Exec("INSERT INTO im_doc_tickets(digest,link_id,fingerprint,expires_at) VALUES(?,?,?,?)", tokenHash(ticket), l.ID, fingerprint, until).Error; e != nil {
					return e
				}
				return audit(tx, "preview")
			})
			return obj{"ticket": ticket, "title": doc.Title, "revision": doc.Rev, "text": p.Text, "expiresAt": until}, e
		}
		if !p.Confirm || p.Ticket == "" {
			return nil, core.Bad("请预览后明确确认本次追加")
		}
		e = r.manage(func(tx *gorm.DB) error {
			if e := refresh(tx); e != nil {
				return e
			}
			result := tx.Exec("DELETE FROM im_doc_tickets WHERE link_id=? AND digest=? AND fingerprint=? AND expires_at>now()", l.ID, tokenHash(p.Ticket), fingerprint)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return core.Conflict
			}
			return audit(tx, "append.request")
		})
		if e != nil {
			return nil, e
		}
		if e = refresh(r.DB); e != nil {
			return nil, e
		}
		e = n.Append(ctx, p.Name, p.Text, uuid.NewString(), p.Revision)
		out = obj{"ok": true}
	case "send":
		if !p.Confirm || !l.Media || !opts.Media || p.MediaID < 1 || !r.Actor.Can("ai:media:export") {
			return nil, core.Denied
		}
		var d mediaJob
		if e = mediaOwner(r.DB, r.Actor).Where("state='succeeded'").First(&d, p.MediaID).Error; e != nil {
			return nil, e
		}
		if _, e = a.mediaScope(r.DB, r.Actor, d, "export"); e != nil {
			return nil, e
		}
		if d.SizeBytes < 1 || d.SizeBytes > 12<<20 {
			return nil, core.Bad("请使用不超过 12 MiB 的作品")
		}
		raw, err := readAsset(r.DB, d.ID)
		if err != nil || int64(len(raw)) != d.SizeBytes {
			return nil, core.Conflict
		}
		if e = refresh(r.DB); e != nil {
			return nil, e
		}
		if e = r.Audit(r.DB, "im.feishu.send.request", fmt.Sprintf("绑定 #%d · 作品 #%d", l.ID, d.ID)); e != nil {
			return nil, e
		}
		e = n.SendFile(ctx, l.RemoteUser, uuid.NewString(), d.Filename, raw)
		out = obj{"ok": true}
	default:
		return nil, core.Bad("请检查飞书操作类型")
	}
	if e != nil {
		if p.Action == "append" || p.Action == "send" {
			_ = audit(r.DB, p.Action+".unconfirmed")
		}
		return nil, botError(e)
	}
	if e = refresh(r.DB); e != nil {
		return nil, e
	}
	if e = audit(r.DB, p.Action); e != nil {
		return nil, e
	}
	return out, nil
}
func botError(e error) error {
	if businessFailure(e) {
		return e
	}
	return core.Fail(502, "内网服务未确认结果，请核对原记录。平台不会自动重发。")
}
func (a *App) stageNext(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	db := a.DB.WithContext(ctx)
	var m imMessage
	if db.Raw(`SELECT m.* FROM im_messages m JOIN im_links l ON l.id=m.link_id JOIN ai_runs a ON a.id=m.run_id
 WHERE m.state='waiting' AND l.enabled AND l.progress AND (m.stage='' OR m.stage='排队中' AND a.state IN ('pending','running'))
 AND m.next_at<=now() ORDER BY m.id LIMIT 1`).Scan(&m).Error != nil || m.ID == 0 {
		return
	}
	l, _, n, e := a.botIdentity(db, m.LinkID)
	if e != nil || m.Alias != l.Alias || !l.Progress {
		return
	}
	var d AgentRun
	if db.Where("user_id=? AND user_revision=? AND agent_id=? AND skill_id=?", l.OwnerID, l.OwnerRevision, l.AgentID, l.SkillID).First(&d, *m.RunID).Error != nil {
		return
	}
	stage := "正在处理"
	if d.State == "queued" {
		stage = "排队中"
	}
	ref, e := n.Progress(ctx, l.RemoteUser, cardKey(m), m.CardRef, stage, "知衡已收到问题。核验权限后会在此更新。")
	if e != nil {
		stage = "等待结果"
		ref = m.CardRef
	}
	db.Model(&m).Where("state='waiting'").Updates(obj{"stage": stage, "card_ref": ref})
}
func cardKey(m imMessage) string {
	return "card_" + tokenHash(fmt.Sprintf("%s/%d/%s", m.Alias, m.ID, m.EventKey))[:32]
}
func (a *App) finishCard(ctx context.Context, n *channels.Native, l imLink, u core.Actor, m imMessage, body string) error {
	db := a.DB.WithContext(ctx)
	ref := m.CardRef
	if ref == "" {
		var e error
		ref, e = n.Progress(ctx, l.RemoteUser, cardKey(m), "", "正在处理", "正在核验答案与授权范围。")
		if e != nil {
			return e
		}
		if e = db.Model(&m).Where("state='sending'").Update("card_ref", ref).Error; e != nil {
			return e
		}
	}
	text := []rune(body)
	if len(text) > 2000 {
		text = append(text[:2000], []rune("…请在平台查看全文。")...)
	}
	// Only publish a bounded, verified answer. Do not expose model deltas,
	// internal reasoning or tool parameters before validation.
	for i := 0; i < 3; i++ {
		end := len(text)
		stage := "已处理"
		if i < 2 && len(text) > 32 {
			end = (i + 1) * len(text) / 3
			stage = "正在呈现结果"
		}
		if _, _, e := a.allowedBot(db, u, l.ID); e != nil {
			return e
		}
		if _, e := n.Progress(ctx, l.RemoteUser, cardKey(m), ref, stage, string(text[:end])); e != nil {
			return e
		}
		if end == len(text) {
			return db.Model(&m).Update("stage", stage).Error
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(350 * time.Millisecond):
		}
	}
	return nil
}
