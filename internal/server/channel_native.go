package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/agent"
	"zhiheng/internal/channels"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type botOption struct {
	Native    *channels.Status `json:"native,omitempty"`
	Media     bool             `json:"media,omitempty"`
	Voice     bool             `json:"voice,omitempty"`
	Calendars []string         `json:"calendars,omitempty"`
	Documents []string         `json:"documents,omitempty"`
	Writable  []string         `json:"writable,omitempty"`
}

func canBotFiles(c config.Channel, u core.Actor, id int64) bool {
	return c.Native != nil && c.Native.Media && agentAllowed(u, id, "ai:channel:media") && agentAllowed(u, id, "ai:agent:attach")
}
func canBotVoice(c config.Channel, u core.Actor) bool {
	return c.Native != nil && c.Native.STT != "" && c.Native.TTS != "" && u.Can("ai:media:view") && u.Can("ai:media:generate") && u.Can("ai:media:export")
}
func (a *App) bot(alias string) (*channels.Native, error) {
	b, ok := a.nativeBots.Load(alias)
	if !ok {
		return nil, core.Fail(503, "当前节点未连接该内网机器人")
	}
	return b.(*channels.Native), nil
}
func (a *App) botOptions(alias string, c config.Channel, u core.Actor) botOption {
	var out botOption
	if c.Native == nil {
		return out
	}
	st := channels.Status{State: "offline"}
	if n, e := a.bot(alias); e == nil {
		st = n.Status()
	}
	out.Native = &st
	out.Media = c.Native.Media && u.Can("ai:channel:media") && u.Can("ai:agent:attach")
	out.Voice = out.Media && canBotVoice(c, u) && c.AllowAnswers && u.Can(answerCode) && a.Cfg.Services.Media[c.Native.STT].Allows(u) && a.Cfg.Services.Media[c.Native.TTS].Allows(u)
	if u.Can("ai:channel:calendar") {
		for k := range c.Native.Calendars {
			out.Calendars = append(out.Calendars, k)
		}
	}
	if u.Can("ai:channel:document") {
		for k := range c.Native.Documents {
			out.Documents = append(out.Documents, k)
		}
		if u.Can("ai:channel:append") {
			out.Writable = slices.Clone(c.Native.Writable)
		}
	}
	slices.Sort(out.Calendars)
	slices.Sort(out.Documents)
	return out
}
func (a *App) allowedBot(db *gorm.DB, u core.Actor, id int64) (imLink, *channels.Native, error) {
	var l imLink
	if db.Where("owner_id=? AND enabled AND bound_at IS NOT NULL AND remote_user<>''", u.ID).First(&l, id).Error != nil {
		return l, nil, core.Denied
	}
	if _, e := a.channelActor(u, l); e != nil {
		return l, nil, e
	}
	if e := store.Fresh(db, u); e != nil {
		return l, nil, e
	}
	n, e := a.bot(l.Alias)
	return l, n, e
}
func (a *App) botIdentity(db *gorm.DB, id int64) (imLink, core.Actor, *channels.Native, error) {
	var l imLink
	if e := db.First(&l, id).Error; e != nil {
		return l, core.Actor{}, nil, e
	}
	u, e := flowUser(db, l.OwnerID, l.OwnerRevision)
	if e != nil {
		return l, u, nil, e
	}
	l, n, e := a.allowedBot(db, u, id)
	return l, u, n, e
}
func (a *App) startBots(ctx context.Context, wg *sync.WaitGroup) {
	workers := false
	for alias, c := range a.Cfg.Services.Channels {
		if c.Native == nil || c.SpaceID != a.spaceID {
			continue
		}
		n := channels.New(c)
		a.nativeBots.Store(alias, n)
		workers = workers || c.Network == "feishu"
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer a.nativeBots.CompareAndDelete(alias, n)
			n.Run(ctx, func(parent context.Context, raw []byte) error {
				if !a.ready.Load() {
					return errors.New("leader not ready")
				}
				m, e := channels.Decode(c, raw)
				if e != nil {
					return nil
				}
				if !a.limiter.Take("native:"+alias, 360, time.Minute) {
					return nil
				}
				job, cancel := context.WithTimeout(parent, 2800*time.Millisecond)
				defer cancel()
				db := a.DB.WithContext(job)
				if m.File == nil {
					_, e = a.acceptChannel(&request{DB: db, RID: config.Random(16)}, alias, c, m, nil, 0)
				} else {
					e = a.queueBotFile(db, alias, m)
				}
				if e != nil && !businessFailure(e) {
					return e
				}
				return nil
			})
		}()
	}
	if workers {
		for _, fn := range []func(context.Context){a.botFileNext, a.botVoiceNext} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				tick := time.NewTicker(800 * time.Millisecond)
				defer tick.Stop()
				for ctx.Err() == nil {
					select {
					case <-ctx.Done():
						return
					case <-tick.C:
						if a.ready.Load() {
							fn(ctx)
						}
					}
				}
			}()
		}
	}
}

type nativeFile struct {
	ID                   int64
	Alias                string
	LinkID               int64
	EventKey             string
	Message              string
	State                string
	CreatedAt, UpdatedAt time.Time
}

func (nativeFile) TableName() string { return "im_native_files" }

// Commit the event key before acknowledging a media event. The short-lived
// work item contains no resource bytes and its metadata is scrubbed on exit.
func (a *App) queueBotFile(db *gorm.DB, alias string, m channels.Message) error {
	if m.Room != "" || m.File == nil {
		return core.Denied
	}
	var l imLink
	if e := db.Where("enabled AND media AND alias=? AND remote_user=? AND bound_at IS NOT NULL", alias, m.Remote).Take(&l).Error; e != nil {
		return e
	}
	if _, _, _, e := a.botIdentity(db, l.ID); e != nil {
		return e
	}
	if m.File.Kind == "audio" && !l.Voice || !a.limiter.Take(fmt.Sprintf("bot-media:%d", l.ID), 12, time.Minute) {
		return core.Denied
	}
	v := nativeFile{Alias: alias, LinkID: l.ID, EventKey: tokenHash(m.ID), Message: core.JSON(m), State: "queued"}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&v).Error
}
func (a *App) botFileNext(ctx context.Context) {
	db := a.DB.WithContext(ctx)
	var v nativeFile
	if db.Raw(`UPDATE im_native_files SET state='running',updated_at=now() WHERE id=(
  SELECT id FROM im_native_files WHERE state='queued' OR state='running' AND updated_at<now()-interval '3 minutes'
  ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING *`).Scan(&v).Error != nil || v.ID == 0 {
		return
	}
	job, stop := context.WithTimeout(ctx, 100*time.Second)
	defer stop()
	state := "processed"
	if e := a.acceptBotFile(job, v); e != nil {
		if ctx.Err() != nil {
			return
		}
		state = "failed"
		if businessFailure(e) {
			state = "blocked"
		}
		// Deliberately omit untrusted names, transcription, keys and service errors.
		db.Clauses(clause.OnConflict{DoNothing: true}).Create(&imMessage{Alias: v.Alias, EventKey: v.EventKey, Digest: tokenHash(v.Message), LinkID: v.LinkID, State: "blocked", Stage: "附件未接收", NextAt: time.Now()})
	}
	db.Model(&v).Updates(obj{"state": state, "message": ""})
}
func (a *App) acceptBotFile(ctx context.Context, v nativeFile) error {
	db := a.DB.WithContext(ctx)
	var m channels.Message
	if time.Since(v.CreatedAt) > 15*time.Minute || json.Unmarshal([]byte(v.Message), &m) != nil || m.File == nil || m.Room != "" || tokenHash(m.ID) != v.EventKey {
		return core.Denied
	}
	l, u, n, e := a.botIdentity(db, v.LinkID)
	if e != nil || !l.Media || l.Alias != v.Alias || l.RemoteUser != m.Remote {
		return core.Denied
	}
	c := a.Cfg.Services.Channels[v.Alias]
	raw, e := n.Resource(ctx, m)
	if e != nil {
		return e
	}
	var files []fileUpload
	switch m.File.Kind {
	case "audio":
		if !l.Voice {
			return core.Denied
		}
		name := "voice.mp3"
		if len(raw) > 4 {
			switch string(raw[:4]) {
			case "OggS":
				name = "voice.opus"
			case "RIFF":
				name = "voice.wav"
			}
		}
		_, text, e := a.botSpeech(ctx, u, l, mediaRequest{Key: tokenHash(fmt.Sprintf("im-stt/%d/%s", l.ID, v.EventKey)), Provider: c.Native.STT, File: &fileUpload{Name: name, Data: raw}, Consent: true})
		if e != nil {
			return e
		}
		m.Text = strings.Join(strings.Fields(string(text)), " ")
		if !core.Text(m.Text, 500) {
			return core.Bad("语音转写内容过长")
		}
	case "file", "image":
		name := m.File.Name
		if m.File.Kind == "image" {
			name = "image.jpg"
			if http.DetectContentType(raw) == "image/png" {
				name = "image.png"
			}
		}
		files = []fileUpload{{Name: name, Data: raw}}
	default:
		return core.Denied
	}
	_, e = a.acceptChannel(&request{DB: db, RID: config.Random(16)}, v.Alias, c, m, files, l.ID)
	return e
}
func (a *App) botSpeech(ctx context.Context, u core.Actor, l imLink, p mediaRequest) (mediaJob, []byte, error) {
	db := a.DB.WithContext(ctx)
	var d mediaJob
	got, e := a.queueMedia(&request{DB: db, Actor: u, RID: config.Random(16)}, p, &l.ID)
	if e != nil {
		return d, nil, e
	}
	d = got.(mediaJob)
	tick := time.NewTicker(600 * time.Millisecond)
	defer tick.Stop()
	for d.pending() {
		select {
		case <-ctx.Done():
			return d, nil, ctx.Err()
		case <-tick.C:
		}
		var next mediaJob
		if e = db.First(&next, d.ID).Error; e != nil {
			return d, nil, e
		}
		d = next
	}
	if d.State != "succeeded" {
		return d, nil, core.Denied
	}
	if _, e = a.mediaScope(db, u, d, "export"); e != nil {
		return d, nil, e
	}
	raw, e := readAsset(db, d.ID)
	return d, raw, e
}
func (a *App) botVoiceNext(ctx context.Context) {
	db := a.DB.WithContext(ctx)
	var m imMessage
	if db.Raw(`UPDATE im_messages SET voice_state='sending',updated_at=now() WHERE id=(
  SELECT id FROM im_messages WHERE state='delivered' AND audio AND voice_state='waiting'
  ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING *`).Scan(&m).Error != nil || m.ID == 0 {
		return
	}
	job, stop := context.WithTimeout(ctx, 100*time.Second)
	defer stop()
	state := "delivered"
	if e := a.voiceReply(job, m); e != nil {
		state = "failed"
	}
	db.Model(&m).Update("voice_state", state)
}
func (a *App) voiceReply(ctx context.Context, m imMessage) error {
	db := a.DB.WithContext(ctx)
	l, u, n, e := a.botIdentity(db, m.LinkID)
	if e != nil || !l.Voice || !l.Answer || m.RunID == nil || m.Alias != l.Alias || time.Since(m.CreatedAt) > 30*time.Minute {
		return core.Denied
	}
	var d AgentRun
	if db.Where("user_id=? AND user_revision=? AND agent_id=? AND skill_id=? AND delegation=? AND state='succeeded' AND kind='chat'", u.ID, u.Revision, l.AgentID, l.SkillID, answerCode).First(&d, *m.RunID).Error != nil {
		return core.Denied
	}
	var answer aiAnswer
	if json.Unmarshal([]byte(d.Output), &answer) != nil {
		return core.Denied
	}
	verify := func() error {
		if _, _, e := a.allowedBot(db, u, l.ID); e != nil {
			return e
		}
		_, who, e := a.authorizeRun(db, u, d)
		if e != nil {
			return e
		}
		return a.verifyAnswer(ctx, db, who, d, answer)
	}
	if e = verify(); e != nil {
		return e
	}
	c := a.Cfg.Services.Channels[l.Alias].Native
	id := tokenHash(fmt.Sprintf("im-tts/%d/%s", l.ID, m.EventKey))
	job, raw, e := a.botSpeech(ctx, u, l, mediaRequest{Key: id, Provider: c.TTS, Voice: c.Voice, Prompt: agent.Clip(answer.Text, 1600), Consent: true})
	if e != nil {
		return e
	}
	if e = verify(); e != nil {
		return e
	}
	return n.SendFile(ctx, l.RemoteUser, "voice_"+id[:32], job.Filename, raw)
}
