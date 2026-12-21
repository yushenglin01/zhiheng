package server

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/channels"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/rules"
	"zhiheng/internal/store"
	"zhiheng/sdk/relay"
)

const linkCode = "ai:channel:link"
const answerCode = "ai:channel:reply"

type ChannelPreferences struct {
	Media         bool `json:"media"`
	Voice         bool `json:"voice"`
	Progress      bool `json:"progress"`
	Follow        bool `json:"follow"`
	GroupsEnabled bool `json:"groupsEnabled"`
	Reviews       bool `json:"reviews"`
	Reports       bool `json:"reports"`
}
type imLink struct {
	ChannelPreferences `gorm:"embedded"`
	ID                 int64      `json:"id"`
	Alias              string     `json:"alias"`
	OwnerID            int64      `json:"-"`
	OwnerRevision      int64      `json:"-"`
	Stamp              string     `json:"-"`
	CodeDigest         string     `json:"-"`
	ExpiresAt          *time.Time `json:"expiresAt,omitempty"`
	RemoteUser         string     `json:"-"`
	BoundAt            *time.Time `json:"boundAt,omitempty"`
	Enabled            bool       `json:"enabled"`
	AgentID            int64      `json:"agentId"`
	SkillID            int64      `json:"skillId"`
	SourceID           *int64     `json:"sourceId,omitempty"`
	Answer             bool       `json:"answer"`
	Signals            bool       `json:"signals"`
	Status             string     `json:"status" gorm:"-"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

func (imLink) TableName() string { return "im_links" }

type imMessage struct {
	CardRef    string    `json:"-"`
	Stage      string    `json:"stage,omitempty"`
	Audio      bool      `json:"audio,omitempty"`
	VoiceState string    `json:"voiceState,omitempty"`
	Topic      string    `json:"topic,omitempty"`
	WorkflowID *int64    `json:"workflowId,omitempty"`
	Answered   string    `json:"-"`
	ID         int64     `json:"id"`
	Alias      string    `json:"alias"`
	LinkID     int64     `json:"linkId"`
	EventKey   string    `json:"-"`
	Digest     string    `json:"-"`
	RunID      *int64    `json:"runId,omitempty"`
	State      string    `json:"state"`
	Attempts   int       `json:"attempts"`
	HTTPCode   int       `json:"httpCode"`
	NextAt     time.Time `json:"nextAt"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (imMessage) TableName() string { return "im_messages" }
func (a *App) channelRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai/channels")
	g.GET("", a.wrap("ai:channel:view", a.channelList))
	g.GET("/options", a.wrap(linkCode, func(r *request) (any, error) { return a.employeeChoices(r, linkCode) }))
	g.POST("/:id/feishu", a.wrap(linkCode, a.feishuTools))
	g.POST("/pair", a.wrap(linkCode, a.channelPair))
	g.DELETE("/:id", a.wrap("ai:channel:view", a.channelDisconnect))
	g.GET("/:id/history", a.wrap("ai:channel:view", a.channelHistory))
	g.POST("/messages/:id/retry", a.wrap(linkCode, a.channelRetry))
	api.POST("/channels/decision/:alias", a.wrap("public", a.channelDecision))
	api.POST("/channels/incoming/:alias", a.wrap("public", a.incoming))
}
func (a *App) channelActor(u core.Actor, l imLink) (core.Actor, error) {
	c, ok := a.Cfg.Services.Channels[l.Alias]
	if !ok || !l.Enabled || l.OwnerID != u.ID || l.OwnerRevision != u.Revision || c.SpaceID != a.spaceID || !c.Allows(u) || l.Stamp != tokenHash(core.JSON(c)) || l.Answer && !c.AllowAnswers {
		return u, core.Denied
	}
	if l.GroupsEnabled && (len(c.Rooms) == 0 || !agentAllowed(u, l.AgentID, "ai:channel:group")) || l.Reviews && !u.Can("ai:channel:review") || l.Reports && !u.Can("ai:channel:report") {
		return u, core.Denied
	}
	code := linkCode
	if l.Answer {
		code = answerCode
	}
	u, e := delegatedIdentity(u, l.AgentID, code)
	if e != nil || !u.Can(linkCode) || l.Signals && (!u.Can("ai:channel:signal") || !u.Can("ai:trigger:emit")) {
		return u, core.Denied
	}
	if c.Native != nil && (l.Reviews || l.Reports) || l.Progress && (c.Native == nil || c.Network != "feishu") || l.Media && !canBotFiles(c, u, l.AgentID) || l.Voice && (!l.Media || !l.Answer || !canBotVoice(c, u)) {
		return u, core.Denied
	}
	return u, nil
}
func (a *App) channelList(r *request) (any, error) {
	type channelOption struct {
		botOption
		Alias        string `json:"alias"`
		Name         string `json:"name"`
		Network      string `json:"network"`
		AllowAnswers bool   `json:"allowAnswers"`
		Groups       bool   `json:"groups"`
	}
	options := []channelOption{}
	for k, c := range a.Cfg.Services.Channels {
		if c.SpaceID == a.spaceID && c.Allows(r.Actor) && r.Actor.Can(linkCode) {
			options = append(options, channelOption{a.botOptions(k, c, r.Actor), k, c.Name, c.Network, c.AllowAnswers && r.Actor.Can(answerCode), len(c.Rooms) > 0 && r.Actor.Can("ai:channel:group")})
		}
	}
	slices.SortFunc(options, func(x, y channelOption) int { return strings.Compare(x.Alias, y.Alias) })
	links := []imLink{}
	if e := r.DB.Where("owner_id=?", r.Actor.ID).Order("enabled DESC,id DESC").Limit(90).Find(&links).Error; e != nil {
		return nil, e
	}
	for i, l := range links {
		state := "linked"
		_, e := a.channelActor(r.Actor, l)
		switch {
		case !l.Enabled:
			state = "disconnected"
		case e != nil:
			state = "invalid"
		case l.BoundAt == nil && l.ExpiresAt != nil && time.Now().Before(*l.ExpiresAt):
			state = "pairing"
		case l.BoundAt == nil:
			state = "expired"
		}
		links[i].Status = state
	}
	return obj{"targets": options, "links": links}, nil
}
func (a *App) channelPair(r *request) (any, error) {
	var p struct {
		ChannelPreferences
		Alias    string `json:"alias"`
		AgentID  int64  `json:"agentId"`
		SkillID  int64  `json:"skillId"`
		SourceID *int64 `json:"sourceId"`
		Answer   bool   `json:"answer"`
		Signals  bool   `json:"signals"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.AgentID <= 0 || p.SkillID <= 0 || p.SourceID != nil && *p.SourceID < 1 {
		return nil, core.Bad("请选择已授权的员工和技能")
	}
	if !a.limiter.Take("im-pair:"+r.Actor.Login, 12, time.Minute) {
		return nil, core.Fail(429, "配对请求太频繁")
	}
	code := "zhbind-" + config.Random(16)
	until := time.Now().Add(10 * time.Minute)
	l := imLink{ChannelPreferences: p.ChannelPreferences, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, Alias: p.Alias, Enabled: true, Stamp: tokenHash(core.JSON(a.Cfg.Services.Channels[p.Alias])), AgentID: p.AgentID, SkillID: p.SkillID, SourceID: p.SourceID, CodeDigest: tokenHash(code), ExpiresAt: &until, Answer: p.Answer, Signals: p.Signals}
	e := r.manage(func(tx *gorm.DB) error {
		who, e := a.channelActor(r.Actor, l)
		if e != nil {
			return e
		}
		cfg, e := a.privateTarget(tx, who, p.AgentID, p.SkillID, p.SourceID)
		if e != nil {
			return e
		}
		if l.Media && cfg.Skill.Kind != "chat" {
			return core.Bad("请为附件和语音选择普通对话技能")
		}
		if e := tx.Model(&imLink{}).Where("alias=? AND enabled AND owner_id=? AND bound_at IS NULL", p.Alias, r.Actor.ID).Updates(obj{"enabled": false, "code_digest": ""}).Error; e != nil {
			return e
		}
		if e := tx.Create(&l).Error; e != nil {
			return e
		}
		return r.Audit(tx, "im.pair", fmt.Sprintf("%s · 员工 #%d · 答案 %t · 事件 %t", l.Alias, l.AgentID, l.Answer, l.Signals))
	})
	if e != nil {
		return nil, e
	}
	return obj{"code": code, "link": l}, nil
}
func (a *App) channelDisconnect(r *request) (any, error) {
	var stopped []int64
	e := r.manage(func(tx *gorm.DB) error {
		res := tx.Model(&imLink{}).Where("id=? AND enabled AND owner_id=?", r.ID(), r.Actor.ID).Updates(obj{"enabled": false, "remote_user": "", "code_digest": ""})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Missing
		}
		if e := tx.Raw(`UPDATE ai_runs SET state='cancelled',ended_at=now(),updated_at=now(),detail='私聊绑定已解除'
 WHERE state IN ('queued','running','pending') AND id IN (SELECT run_id FROM im_messages WHERE link_id=?) RETURNING id`, r.ID()).Scan(&stopped).Error; e != nil {
			return e
		}
		if e := tx.Model(&imMessage{}).Where("link_id=? AND state IN ('waiting','queued','sending')", r.ID()).Update("state", "blocked").Error; e != nil {
			return e
		}
		return r.Audit(tx, "im.disconnect", fmt.Sprint(r.ID()))
	})
	if e == nil {
		for _, id := range stopped {
			a.abortRun(id)
		}
	}
	return obj{"ok": true}, e
}
func (a *App) channelHistory(r *request) (any, error) {
	var l imLink
	if e := r.DB.Where("owner_id=?", r.Actor.ID).First(&l, r.ID()).Error; e != nil {
		return nil, e
	}
	rows := []imMessage{}
	e := r.DB.Where("link_id=?", l.ID).Order("id DESC").Limit(80).Find(&rows).Error
	return rows, e
}
func (a *App) channelRetry(r *request) (any, error) {
	if !a.limiter.Take("im-retry:"+r.Actor.Login, 10, time.Minute) {
		return nil, core.Fail(429, "请稍后再试")
	}
	err := r.manage(func(tx *gorm.DB) error {
		var l imLink
		if e := tx.Where("owner_id=? AND enabled AND id IN (SELECT link_id FROM im_messages WHERE id=?)", r.Actor.ID, r.ID()).Take(&l).Error; e != nil {
			return e
		}
		if _, e := a.channelActor(r.Actor, l); e != nil {
			return e
		}
		res := tx.Model(&imMessage{}).Where("id=? AND state='failed' AND created_at>now()-interval '24 hours'", r.ID()).Updates(obj{"state": "queued", "next_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "im.retry", fmt.Sprint(r.ID()))
	})
	return obj{"ok": true}, err
}
func (a *App) incoming(r *request) (any, error) {
	alias := r.Param("alias")
	c, ok := a.Cfg.Services.Channels[alias]
	if !ok || c.Native != nil || c.SpaceID != a.spaceID || r.GetHeader("Cookie") != "" || r.GetHeader("Authorization") != "" {
		return nil, core.Denied
	}
	if !a.limiter.Take("im-in:"+r.ClientIP(), 360, time.Minute) {
		return nil, core.Fail(429, "请求过于频繁")
	}
	raw, e := io.ReadAll(io.LimitReader(r.Request.Body, 65537))
	if e != nil || !relay.Valid(c.InKey(), r.Request.Header, relay.Prefix(a.spaceID, alias), raw, time.Now()) {
		return nil, core.Denied
	}
	m, e := channels.Decode(c, raw)
	if e != nil {
		return nil, e
	}
	return a.acceptChannel(r, alias, c, m, nil, 0)
}
func (a *App) acceptChannel(r *request, alias string, c config.Channel, m channels.Message, files []fileUpload, requiredLink int64) (any, error) {
	pair := m.File == nil && strings.HasPrefix(m.Text, "zhbind-")
	row := imMessage{Alias: alias, EventKey: tokenHash(m.ID), Digest: tokenHash(core.JSON(m)), State: "queued", NextAt: time.Now()}
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		// Serialize equal event keys before checking for a previously accepted callback.
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338123,hashtext(?))", alias+row.EventKey).Error; e != nil {
			return e
		}
		var prev imMessage
		e := tx.Select("id,digest").Where("alias=? AND event_key=?", alias, row.EventKey).Take(&prev).Error
		if e == nil {
			if prev.Digest != row.Digest {
				return core.Conflict
			}
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		var l imLink
		q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("enabled AND alias=?", alias)
		if pair {
			q = q.Where("code_digest=? AND bound_at IS NULL AND expires_at>now()", tokenHash(m.Text))
		} else {
			q = q.Where("remote_user=? AND bound_at IS NOT NULL", m.Remote)
		}
		if e := q.Take(&l).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return core.Denied
			}
			return e
		}
		if requiredLink != 0 && (l.ID != requiredLink || !l.Media || m.File == nil) {
			return core.Denied
		}
		row.Audio = m.File != nil && m.File.Kind == "audio"
		if row.Audio {
			row.VoiceState = "waiting"
		}
		if row.Audio && !l.Voice {
			return core.Denied
		}
		row.LinkID = l.ID
		u, e := flowUser(tx, l.OwnerID, l.OwnerRevision)
		if e != nil {
			return e
		}
		who, e := a.channelActor(u, l)
		if e != nil {
			return e
		}
		if m.Room != "" && (!l.GroupsEnabled || pair) {
			return core.Denied
		}
		action := "im.bound"
		if pair {
			if e := tx.Model(&l).Updates(obj{"remote_user": m.Remote, "bound_at": time.Now(), "code_digest": "", "expires_at": nil}).Error; e != nil {
				return e
			}
		} else {
			thread, e := channelConversation(tx, l, m)
			if e != nil {
				return e
			}
			if m.File == nil && strings.HasPrefix(m.Text, "/") && l.Follow {
				action = "im.command"
				if e := a.channelCommand(tx, who, l, m, &row, thread); e != nil {
					return e
				}
			} else {
				action = "im.receive"
				if e := a.reservePrivateJob(tx, who); e != nil {
					return e
				}
				checked, e := preflightFiles(who, l.AgentID, files, true)
				if e != nil {
					return e
				}
				var d AgentRun
				if e = a.prepareRun(tx, who, l.AgentID, r.RID, runInput{checked: checked, Key: config.Random(28), SkillID: l.SkillID, SourceID: l.SourceID, Question: m.Text, OverrideID: thread.ModelID}, &d); e != nil {
					return e
				}
				if d.Kind == "tool" {
					return core.Denied
				}
				d.Delegation = linkCode
				if l.Answer {
					d.Delegation = answerCode
				}
				if l.Follow && thread.Latest != nil && (d.Kind == "chat" || d.Kind == "data") {
					if e := continueChannel(tx, &d, thread); e != nil {
						return e
					}
				}
				if e = tx.Create(&d).Error; e != nil {
					return e
				}
				if e = saveFiles(tx, d, checked); e != nil {
					return e
				}
				if l.Follow {
					thread.Latest = &d.ID
					if err := thread.store(tx); err != nil {
						return err
					}
				}
				row.RunID = &d.ID
				row.State = "waiting"
				if m.File == nil && l.Signals && m.Room == "" {
					event := rules.Event{Message: rules.Message{EventID: row.EventKey, Topic: "channel_message", Sender: m.Remote, Channel: c.Network, Content: m.Text}}
					if e := event.Message.Validate(); e != nil {
						return e
					}
					if _, e := emitPrivate(tx, l.OwnerID, "im:"+fmt.Sprint(l.ID), event, nil); e != nil {
						return e
					}
				}
			}
		}
		if e := tx.Create(&row).Error; e != nil {
			return e
		}
		if e = store.Fresh(tx, u); e != nil {
			return e
		}
		return store.Audit(tx, u, action, fmt.Sprintf("%s · #%d", alias, row.ID), "success", r.RID)
	})
	return obj{"ok": true}, err
}
func (a *App) currentChannel(tx *gorm.DB, u core.Actor, d AgentRun) error {
	var l imLink
	if err := tx.Where("enabled AND owner_id=? AND agent_id=? AND skill_id=? AND id IN (SELECT link_id FROM im_messages WHERE run_id=?)", u.ID, d.AgentID, d.SkillID, d.ID).Take(&l).Error; err != nil {
		return core.Denied
	}
	_, e := a.channelActor(u, l)
	return e
}
func (a *App) currentSignal(tx *gorm.DB, origin string, owner int64) bool {
	s, ok := strings.CutPrefix(origin, "im:")
	if !ok {
		return true
	}
	id, e := strconv.ParseInt(s, 10, 64)
	if e != nil || id < 1 {
		return false
	}
	var l imLink
	if tx.Where("owner_id=? AND enabled AND signals", owner).First(&l, id).Error != nil {
		return false
	}
	u, e := flowUser(tx, owner, l.OwnerRevision)
	if e != nil {
		return false
	}
	_, e = a.channelActor(u, l)
	return e == nil
}
