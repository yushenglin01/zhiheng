package server

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
	"zhiheng/internal/genmedia"
	"zhiheng/internal/store"
)

func (a *App) mediaRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai/media")
	g.GET("", a.wrap("ai:media:view", a.listMedia))
	g.POST("", a.wrap("ai:media:generate", a.createMedia))
	g.GET("/:id", a.wrap("ai:media:view", a.mediaStatus))
	g.GET("/:id/file", a.wrap("ai:media:export", a.mediaFile))
	g.POST("/:id/cancel", a.wrap("ai:media:generate", a.changeMedia(false)))
	g.DELETE("/:id", a.wrap("ai:media:remove", a.changeMedia(true)))
}

type mediaJob struct {
	IMLinkID      *int64     `json:"-" gorm:"column:im_link_id"`
	ID            int64      `json:"id"`
	OwnerID       int64      `json:"-"`
	OwnerRevision int64      `json:"-"`
	RunID         *int64     `json:"runId,omitempty"`
	Provider      string     `json:"provider"`
	ServiceStamp  string     `json:"-"`
	Kind          string     `json:"kind"`
	Prompt        string     `json:"prompt"`
	Voice         string     `json:"voice,omitempty"`
	SourceName    string     `json:"sourceName,omitempty"`
	PublicKey     string     `json:"-"`
	Fingerprint   string     `json:"-"`
	RequestID     string     `json:"-"`
	State         string     `json:"state"`
	Detail        string     `json:"detail,omitempty"`
	Handle        string     `json:"-"`
	NextAt        *time.Time `json:"-"`
	SubmittedAt   *time.Time `json:"-"`
	EndedAt       *time.Time `json:"endedAt,omitempty"`
	ExpiredAt     time.Time  `json:"expiredAt"`
	MIME          string     `json:"mime,omitempty" gorm:"column:mime"`
	Filename      string     `json:"filename,omitempty"`
	SizeBytes     int64      `json:"size,omitempty"`
	Revision      int64      `json:"revision"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}
type mediaContent struct {
	MediaID int64 `gorm:"primaryKey;autoIncrement:false"`
	Digest  string
	Body    []byte
}

func (mediaJob) TableName() string     { return "ai_media" }
func (mediaContent) TableName() string { return "ai_media_content" }
func (s mediaJob) pending() bool {
	return slices.Contains([]string{"queued", "submitting", "polling"}, s.State)
}
func mediaLimit(s config.MediaService) int {
	if s.Daily == 0 {
		return 20
	}
	return s.Daily
}
func mediaOwner(db *gorm.DB, u core.Actor) *gorm.DB {
	return db.Where("owner_id=? AND owner_revision=? AND state NOT IN ('expired','removed') AND expired_at>now()", u.ID, u.Revision)
}
func (a *App) mediaScope(db *gorm.DB, u core.Actor, d mediaJob, action string) (config.MediaService, error) {
	c, ok := a.Cfg.Services.Media[d.Provider]
	if !ok || !u.Can("ai:media:view") || !u.Can("ai:media:"+action) || !c.Allows(u) || d.OwnerID != u.ID || d.OwnerRevision != u.Revision || tokenHash(core.JSON(c)) != d.ServiceStamp || d.Kind != c.Kind || !d.ExpiredAt.After(time.Now()) {
		return c, core.Denied
	}
	if d.IMLinkID != nil {
		l, _, e := a.allowedBot(db, u, *d.IMLinkID)
		if e != nil || !l.Voice {
			return c, core.Denied
		}
		bot := a.Cfg.Services.Channels[l.Alias].Native
		if d.Provider != bot.STT && d.Provider != bot.TTS {
			return c, core.Denied
		}
	}
	if d.RunID != nil {
		var r AgentRun
		if err := db.Where("user_id=? AND user_revision=? AND state='succeeded' AND kind='chat' AND NOT hidden AND thread_id IS NOT NULL AND flow_run_id IS NULL AND board_id IS NULL", u.ID, u.Revision).First(&r, *d.RunID).Error; err != nil {
			return c, err
		}
		if d.ID != 0 && idValue(r.ArtifactID) == d.ID && (!a.creationChoice(u, r) || d.pending() && action == "generate" && requireFeature(db, chatCreation, u.ID, 0) != nil) {
			return c, core.Denied
		}
		t, e := a.getThread(db, u, *r.ThreadID, false)
		if e != nil || t.State == "trash" {
			return c, core.Denied
		}
		if _, _, e = a.authorizeRun(db, u, r); e != nil {
			return c, e
		}
	}
	return c, nil
}
func (a *App) listMedia(r *request) (any, error) {
	items := []mediaJob{}
	providers := []obj{}
	aliases := []string{}
	for alias, c := range a.Cfg.Services.Media {
		if c.Allows(r.Actor) {
			aliases = append(aliases, alias)
		}
	}
	sort.Strings(aliases)
	for _, alias := range aliases {
		c := a.Cfg.Services.Media[alias]
		providers = append(providers, obj{"alias": alias, "name": c.Name, "kind": c.Kind, "voices": c.Voices, "daily": mediaLimit(c)})
	}
	if r.Query("providers") == "1" {
		return obj{"providers": providers}, nil
	}
	var jobs []mediaJob
	q := mediaOwner(r.DB, r.Actor)
	if r.Query("runId") != "" {
		id, e := positiveMediaID(r.Query("runId"))
		if e != nil {
			return nil, e
		}
		q = q.Where("run_id=?", id)
	}
	if r.Query("before") != "" {
		id, e := positiveMediaID(r.Query("before"))
		if e != nil {
			return nil, e
		}
		q = q.Where("id<?", id)
	}
	if e := q.Order("id DESC").Limit(41).Find(&jobs).Error; e != nil {
		return nil, e
	}
	var before int64
	if len(jobs) > 40 {
		before = jobs[39].ID
		jobs = jobs[:40]
	}
	for _, d := range jobs {
		if _, err := a.mediaScope(r.DB, r.Actor, d, "view"); err == nil {
			items = append(items, d)
		}
	}
	return obj{"providers": providers, "items": items, "before": before}, nil
}
func positiveMediaID(s string) (int64, error) {
	var n int64
	if _, e := fmt.Sscan(s, &n); e != nil || n <= 0 || fmt.Sprint(n) != s {
		return 0, core.Bad("作品位置错误")
	}
	return n, nil
}

type mediaRequest struct {
	Key      string      `json:"key"`
	Provider string      `json:"provider"`
	RunID    *int64      `json:"runId,omitempty"`
	Prompt   string      `json:"prompt"`
	Voice    string      `json:"voice"`
	Consent  bool        `json:"consent"`
	File     *fileUpload `json:"file,omitempty"`
}

func (p mediaRequest) validate(c config.MediaService) error {
	if !jobID.MatchString(p.Key) || !p.Consent || p.RunID != nil && *p.RunID < 1 || !utf8.ValidString(p.Prompt) || utf8.RuneCountInString(p.Prompt) > 4000 || strings.IndexFunc(p.Prompt, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) >= 0 || c.Kind != "stt" && p.Prompt == "" {
		return core.Bad("请提供有效的创作指令并确认内网处理，最多 4000 字")
	}
	if c.Kind == "tts" && !slices.Contains(c.Voices, p.Voice) || c.Kind != "tts" && p.Voice != "" {
		return core.Bad("请选择已发布的音色")
	}
	if (c.Kind == "stt" || c.Kind == "edit") != (p.File != nil) {
		return core.Bad("请核对所选服务的素材要求")
	}
	if p.File == nil {
		return nil
	}
	f, e := parseFile(*p.File)
	if e != nil || strings.ContainsAny(p.File.Name, "\";") {
		return core.Bad("请输入有效的本地文件")
	}
	if c.Kind == "edit" && !strings.HasPrefix(f.MIME, "image/") || c.Kind == "stt" && !strings.HasPrefix(f.MIME, "audio/") {
		return core.Bad("图片编辑只接受 PNG、JPEG，语音识别只接受 WAV、MP3、Ogg Opus")
	}
	kind := "image"
	if c.Kind == "stt" {
		kind = "music"
	}
	if _, err := genmedia.Check(kind, p.File.Data); err != nil {
		return core.Bad("素材内容不完整或不受支持")
	}
	return nil
}
func (a *App) createMedia(r *request) (any, error) {
	if !a.limiter.Take("media:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Fail(429, "创作请求过于频繁")
	}
	var p mediaRequest
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return a.queueMedia(r, p, nil)
}
func (a *App) queueMedia(r *request, p mediaRequest, linkID *int64) (any, error) {
	c, ok := a.Cfg.Services.Media[p.Provider]
	if !ok || !c.Allows(r.Actor) {
		return nil, core.Denied
	}
	p.Prompt = strings.TrimSpace(p.Prompt)
	if err := p.validate(c); err != nil {
		return nil, err
	}
	fp := tokenHash(core.JSON(p))
	now := time.Now()
	d := mediaJob{IMLinkID: linkID, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, RunID: p.RunID, Provider: p.Provider, ServiceStamp: tokenHash(core.JSON(c)), Kind: c.Kind, Prompt: p.Prompt, Voice: p.Voice, PublicKey: p.Key, Fingerprint: fp, RequestID: r.RID, State: "queued", NextAt: &now, ExpiredAt: now.Add(14 * 24 * time.Hour), Revision: 1}
	if p.File != nil {
		d.SourceName = p.File.Name
	}
	e := r.manage(func(tx *gorm.DB) error {
		if _, e := a.mediaScope(tx, r.Actor, d, "generate"); e != nil {
			return e
		}
		var old mediaJob
		err := tx.Where("owner_id=? AND public_key=?", r.Actor.ID, p.Key).First(&old).Error
		if err == nil {
			if idValue(old.IMLinkID) != idValue(linkID) || old.Fingerprint != fp || old.OwnerRevision != r.Actor.Revision || old.ServiceStamp != d.ServiceStamp || old.State == "removed" || !old.ExpiredAt.After(now) {
				return core.Conflict
			}
			d = old
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var usage struct {
			Jobs   int
			Active int
			Space  int64
		}
		if e := tx.Raw(`SELECT count(*) FILTER (WHERE provider=? AND created_at>now()-interval '24 hours') jobs,
  count(*) FILTER (WHERE state IN ('queued','submitting','polling')) active,
  coalesce(sum(CASE WHEN state IN ('queued','submitting','polling') THEN 33554432 ELSE size_bytes END),0) space
  FROM ai_media WHERE owner_id=? AND created_at>now()-interval '15 days'`, p.Provider, r.Actor.ID).Scan(&usage).Error; e != nil {
			return e
		}
		if usage.Jobs >= mediaLimit(c) || usage.Active >= 4 || usage.Space+genmedia.Max > 512<<20 {
			return core.Fail(429, "已达服务 24 小时限额、4 个并行任务或 512 MiB 个人空间上限")
		}
		if err := tx.Create(&d).Error; err != nil {
			return err
		}
		if p.File != nil {
			if err := tx.Create(&mediaContent{d.ID, extensions.Digest(p.File.Data), p.File.Data}).Error; err != nil {
				return err
			}
		}
		return r.Audit(tx, "media.create", fmt.Sprint(d.ID))
	})
	return d, e
}
func readAsset(db *gorm.DB, id int64) ([]byte, error) {
	var c mediaContent
	if e := db.First(&c, "media_id=?", id).Error; e != nil {
		return nil, e
	}
	if c.Digest != extensions.Digest(c.Body) {
		return nil, core.Conflict
	}
	return c.Body, nil
}
func (a *App) mediaFile(r *request) (any, error) {
	var d mediaJob
	if e := mediaOwner(r.DB, r.Actor).Where("state='succeeded'").First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	if _, e := a.mediaScope(r.DB, r.Actor, d, "export"); e != nil {
		return nil, e
	}
	b, e := readAsset(r.DB, d.ID)
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != d.SizeBytes {
		return nil, core.Conflict
	}
	if e = r.Audit(r.DB, "media.export", fmt.Sprint(d.ID)); e != nil {
		return nil, e
	}
	if e = store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	r.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, d.Filename))
	r.Data(200, d.MIME, b)
	return nil, nil
}
func (a *App) changeMedia(remove bool) endpoint {
	return func(r *request) (any, error) {
		var p revisionBody
		if e := r.BindJSON(&p); e != nil {
			return nil, e
		}
		var d mediaJob
		e := r.manage(func(tx *gorm.DB) error {
			if e := mediaOwner(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, r.ID()).Error; e != nil {
				return e
			}
			if d.Revision != p.Revision || !remove && !d.pending() {
				return core.Conflict
			}
			state, detail := "cancelled", "已停止处理，不再获取结果。已提交的内网服务可能仍在运行"
			if remove {
				state = "removed"
				detail = ""
			}
			if e := endMedia(tx, &d, state, detail, genmedia.Output{}); e != nil {
				return e
			}
			return r.Audit(tx, "media."+state, fmt.Sprint(d.ID))
		})
		if e == nil {
			a.abortMedia(d.ID)
		}
		return obj{"ok": true}, e
	}
}
