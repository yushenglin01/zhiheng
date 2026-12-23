package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
	"zhiheng/sdk/plugin"
)

type AgentRun struct {
	GrowthRefs       string     `json:"-"`
	SharedCount      int        `json:"sharedCount,omitempty"`
	PersonalSkillID  int64      `json:"personalSkillId,omitempty"`
	StudyID          int64      `json:"studyId,omitempty"`
	PeerTask         string     `json:"-"`
	PeerContext      string     `json:"-"`
	PeerMessage      string     `json:"-"`
	ArtifactKind     string     `json:"artifactKind,omitempty"`
	ArtifactProvider string     `json:"artifactProvider,omitempty"`
	ArtifactVoice    string     `json:"artifactVoice,omitempty"`
	ArtifactStamp    string     `json:"-"`
	ArtifactID       *int64     `json:"artifactId,omitempty"`
	ArtifactError    string     `json:"artifactError,omitempty"`
	FactRefs         string     `json:"-"`
	FactCount        int        `json:"factCount,omitempty"`
	TranscriptUntil  *time.Time `json:"transcriptUntil,omitempty"`
	StopRequestedAt  *time.Time `json:"stopRequestedAt,omitempty"`
	ReuseID          *int64     `json:"reuseId,omitempty"`
	EmbedID          *int64     `json:"-"`
	TokenID          *int64     `json:"-"`
	DrillRow         int        `json:"drillRow,omitempty"`
	DrillGroup       string     `json:"drillGroup,omitempty"`
	PlanRole         string     `json:"-"`
	BoardID          *int64     `json:"-"`
	Delegation       string     `json:"-"`
	ContextIDs       []int64    `json:"-" gorm:"serializer:json;type:jsonb;default:'[]'"`
	ToolArguments    string     `json:"-"`
	ThreadID         *int64     `json:"threadId,omitempty"`
	OverrideID       *int64     `json:"overrideId,omitempty"`
	QuoteFragment    string     `json:"quoteFragment,omitempty"`
	Effort           string     `json:"effort,omitempty"`
	QuoteID          *int64     `json:"quoteId,omitempty"`
	ReplacedID       *int64     `json:"replacedId,omitempty"`
	Hidden           bool       `json:"-"`
	FileCount        int        `json:"fileCount,omitempty"`
	HistoryCache     string     `json:"-"`
	FileRoute        string     `json:"-"`
	FileStamp        string     `json:"-"`
	MemoryRefs       string     `json:"-"`
	MemoryCount      int        `json:"memoryCount,omitempty"`
	FlowRunID        *int64     `json:"-"`
	FlowWait         bool       `json:"-"`
	FlowReceive      bool       `json:"-"`
	FlowRecovered    bool       `json:"-"`
	FlowStep         string     `json:"-"`
	ID               int64      `json:"id"`
	PublicKey        string     `json:"-"`
	UserID           int64      `json:"userId"`
	UserRevision     int64      `json:"-"`
	AgentID          int64      `json:"agentId"`
	AgentRevision    int64      `json:"agentRevision"`
	ModelRevision    int64      `json:"modelRevision"`
	SkillID          int64      `json:"skillId"`
	Phase            string     `json:"phase,omitempty"`
	ServiceAlias     string     `json:"serviceAlias,omitempty"`
	Switched         bool       `json:"switched,omitempty"`
	SkillRevision    int64      `json:"skillRevision"`
	ToolRevision     int64      `json:"toolRevision,omitempty"`
	ToolName         string     `json:"toolName,omitempty"`
	ProviderVersion  string     `json:"-"`
	ExecutionInput   string     `json:"-"`
	Kind             string     `json:"kind"`
	AgentName        string     `json:"agentName"`
	ModelName        string     `json:"modelName"`
	SkillName        string     `json:"skillName"`
	SourceID         *int64     `json:"sourceId,omitempty"`
	ReleaseID        *int64     `json:"version,omitempty"`
	PreviousID       *int64     `json:"previousId,omitempty"`
	State            string     `json:"state"`
	ReviewBy         *int64     `json:"reviewBy,omitempty"`
	ReviewedAt       *time.Time `json:"reviewedAt,omitempty"`
	Reason           string     `json:"reason,omitempty"`
	Question         string     `json:"-"`
	Output           string     `json:"-"`
	Detail           string     `json:"detail,omitempty"`
	RequestID        string     `json:"requestId"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	EndedAt          *time.Time `json:"endedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

func (AgentRun) TableName() string { return "ai_runs" }

type aiAnswer struct {
	project      *labCommit
	Brief        []office.BriefBlock `json:"brief,omitempty"`
	GoalTool     *goalTool           `json:"goalTool,omitempty"`
	historyCache string
	Context      *contextUsage      `json:"context,omitempty"`
	Route        *routeReceipt      `json:"route,omitempty"`
	Files        []plugin.File      `json:"files,omitempty"`
	Structured   json.RawMessage    `json:"structured,omitempty"`
	Text         string             `json:"text"`
	Result       *core.Result       `json:"result,omitempty"`
	Evidence     *knowledgeEvidence `json:"evidence,omitempty"`
}

var jobID = regexp.MustCompile("^[a-zA-Z0-9_-]{16,64}$")

func (a *App) resolveEmployee(db *gorm.DB, user core.Actor, id, selected int64) (workerConfig, core.Actor, error) {
	return a.resolveWithOverride(db, user, id, selected, nil)
}
func (a *App) resolveWithOverride(db *gorm.DB, user core.Actor, id, selected int64, override *int64) (workerConfig, core.Actor, error) {
	var emp assistant
	if !agentAllowed(user, id, "ai:agent:run") {
		return workerConfig{}, user, core.Denied
	}
	if e := db.First(&emp, id).Error; e != nil {
		return workerConfig{}, user, e
	}
	if !emp.Active {
		return workerConfig{}, user, core.Denied
	}
	if override != nil {
		if *override <= 0 || !slices.Contains(emp.Bindings.Models, *override) {
			return workerConfig{}, user, core.Denied
		}
		emp.ModelID = *override
	}
	cfg, e := a.configFor(db, emp, selected)
	if override != nil && cfg.Skill.Kind != "chat" {
		return cfg, user, core.Denied
	}
	if e != nil {
		return cfg, user, e
	}
	if cfg.MCP.Extension != nil && !cfg.MCP.Extension.Allows(user) {
		return cfg, user, core.Denied
	}
	scoped, e := agentIdentity(user, emp.ID, cfg.Skill.Kind)
	if ext := cfg.MCP.Extension; ext.IsAction() && !agentAllowed(scoped, emp.ID, ext.Permission()) {
		return cfg, scoped, core.Denied
	}
	return cfg, scoped, e
}
func (a *App) authorizeRun(db *gorm.DB, u core.Actor, d AgentRun) (workerConfig, core.Actor, error) {
	return a.authorizeRunDecision(db, u, d, false)
}

// A rejection consumes no project or package. Still verify the reviewer,
// the initiating identity, all grants, tool parameters and employee stamp.
func (a *App) authorizeRunDecision(db *gorm.DB, u core.Actor, d AgentRun, declining bool) (workerConfig, core.Actor, error) {
	if u.ID != d.UserID || u.Revision != d.UserRevision {
		return workerConfig{}, u, core.Denied
	}
	if d.TokenID != nil {
		var e error
		if u, e = a.authorizeTokenRun(db, u, d); e != nil {
			return workerConfig{}, u, e
		}
	}
	if d.EmbedID != nil && (d.State == "pending" || d.State == "running" || d.State == "queued") {
		if e := a.currentEmbed(db, u, d); e != nil {
			return workerConfig{}, u, e
		}
	}
	if (d.Delegation == linkCode || d.Delegation == answerCode) && (d.State == "running" || d.State == "queued" || d.State == "pending") {
		if e := a.currentChannel(db, u, d); e != nil {
			return workerConfig{}, u, e
		}
	}
	if d.Delegation != "" {
		var e error
		if u, e = delegatedIdentity(u, d.AgentID, d.Delegation); e != nil {
			return workerConfig{}, u, e
		}
	}
	if d.Delegation == writeCode {
		if e := authorizeWriting(db, u, d); e != nil {
			return workerConfig{}, u, e
		}
	}
	if d.FlowRunID != nil {
		var err error
		u, err = flowIdentity(u, d.AgentID, d.FlowReceive)
		if err != nil {
			return workerConfig{}, u, err
		}
	}
	if d.ArtifactKind != "" && (d.State == "pending" || d.State == "running" || d.State == "queued") && (!a.creationChoice(u, d) || requireFeature(db, chatCreation, u.ID, 0) != nil) {
		return workerConfig{}, u, core.Denied
	}
	if d.FileCount > 0 && !agentAllowed(u, d.AgentID, "ai:agent:attach") {
		return workerConfig{}, u, core.Denied
	}
	c, who, e := a.resolveWithOverride(db, u, d.AgentID, d.SkillID, d.OverrideID)
	if e != nil {
		return c, who, e
	}
	if d.Effort != "" && (d.Kind != "chat" || !effortAllowed(c.Services) || !slices.Contains([]string{"low", "medium", "high"}, d.Effort)) {
		return c, who, core.Denied
	}
	if c.MCP.Extension != nil && !c.MCP.Extension.IsAction() && d.ToolArguments != "" && !extensionFiles(who, d.AgentID) {
		return c, who, core.Denied
	}
	if e := checkLab(db, who, d, c, declining && d.State == "pending"); e != nil {
		return c, who, e
	}
	expected, err := a.renderSkill(db, c, d.Question)
	if err != nil {
		return c, who, err
	}
	if c.Agent.Revision != d.AgentRevision || c.Skill.Revision != d.SkillRevision || c.Model.Revision != d.ModelRevision || d.Kind != c.Skill.Kind || c.Tool.Revision != d.ToolRevision || d.ProviderVersion != c.providerStamp() || d.ExecutionInput != expected {
		return c, who, core.Fail(409, "配置已更新，请重新发起")
	}
	if d.Kind == "data" {
		if d.SourceID == nil || d.ReleaseID == nil || c.Agent.SourceID != nil && *d.SourceID != *c.Agent.SourceID {
			return c, who, core.Denied
		}
		if d.DrillRow != 0 || d.DrillGroup != "" {
			if _, e := drillQuery(db, who, d); e != nil {
				return c, who, e
			}
		}
		if e = freshQuery(db, who, *d.SourceID, *d.ReleaseID); e != nil {
			return c, who, e
		}
	}
	if err := a.validateChatSources(db, u, d); err != nil {
		return c, who, err
	}
	if _, e := a.recall(db, u, d); e != nil {
		return c, who, e
	}
	if _, e := a.recallFacts(db, u, d); e != nil {
		return c, who, e
	}
	if e := enforceGuard(db, who, d, nil); e != nil {
		return c, who, e
	}
	if e := a.checkApproval(db, d, who); e != nil {
		return c, who, e
	}
	return c, who, store.Fresh(db, who)
}

type runInput struct {
	Creation      *creationRequest `json:"creation,omitempty"`
	QuoteFragment string           `json:"quoteFragment,omitempty"`
	ReuseFiles    bool             `json:"reuseFiles,omitempty"`
	ChangeModel   bool             `json:"changeModel,omitempty"`
	Effort        string           `json:"effort,omitempty"`
	Arguments     map[string]any   `json:"arguments,omitempty"`
	ThreadID      *int64           `json:"threadId,omitempty"`
	OverrideID    *int64           `json:"overrideId,omitempty"`
	QuoteID       *int64           `json:"quoteId,omitempty"`
	ReplaceID     *int64           `json:"replaceId,omitempty"`
	Files         []fileUpload     `json:"files,omitempty"`
	RouteModelID  *int64           `json:"routeModelId,omitempty"`
	RouteFiles    bool             `json:"routeFiles,omitempty"`
	Consent       bool             `json:"consent,omitempty"`
	checked       []messageFile
	Memories      []preferenceRef `json:"memories,omitempty"`
	Key           string          `json:"key"`
	Question      string          `json:"question"`
	SkillID       int64           `json:"skillId"`
	SourceID      *int64          `json:"sourceId"`
	PreviousID    *int64          `json:"previousId"`
}

// prepareRun resolves one employee, skill, service and data release under the
// caller's current rights. Workflow jobs and interactive jobs share this path.
func (a *App) prepareRun(tx *gorm.DB, actor core.Actor, employee int64, rid string, p runInput, d *AgentRun) error {
	c, u, e := a.resolveWithOverride(tx, actor, employee, p.SkillID, p.OverrideID)
	if e != nil {
		return e
	}
	if p.Effort != "" && (c.Skill.Kind != "chat" || !effortAllowed(c.Services) || !slices.Contains([]string{"low", "medium", "high"}, p.Effort)) {
		return core.Bad("当前模型或备用服务未启用该推理强度")
	}
	if p.ChangeModel && (c.Skill.Kind != "chat" || p.ThreadID == nil || p.ReplaceID != nil) {
		return core.Bad("请在原文本会话使用新模型发送下一条消息")
	}
	route, e := a.planFileRoute(tx, actor, c, p)
	if e != nil {
		return e
	}
	text, e := a.renderSkill(tx, c, p.Question)
	if e != nil {
		return e
	}
	if c.Skill.Kind != "chat" && !core.Text(text, 700) {
		return core.Bad("请将问题缩短为单行 700 字内")
	}
	if c.Skill.Kind == "knowledge" && !core.Text(text, 500) {
		return core.Bad("请将检索内容缩短至 500 字内")
	}
	*d = AgentRun{OverrideID: p.OverrideID, QuoteID: p.QuoteID, ReplacedID: p.ReplaceID, FileCount: len(p.checked), FileStamp: filesStamp(p.checked), PublicKey: p.Key, SkillID: c.Skill.ID, AgentID: c.Agent.ID, AgentName: c.Agent.Name, AgentRevision: c.Agent.Revision, SkillName: c.Skill.Name, SkillRevision: c.Skill.Revision, ModelName: c.Model.Name, ModelRevision: c.Model.Revision, UserID: u.ID, UserRevision: u.Revision, RequestID: rid, Question: p.Question, PreviousID: p.PreviousID, Kind: c.Skill.Kind, State: "queued"}
	d.Effort = p.Effort
	d.QuoteFragment = p.QuoteFragment
	d.ThreadID = p.ThreadID
	d.FileRoute = route
	d.ToolRevision = c.Tool.Revision
	d.ProviderVersion = c.providerStamp()
	d.ExecutionInput = text
	if len(p.Arguments) > 0 {
		if c.MCP.Extension != nil && !c.MCP.Extension.IsAction() && !extensionFiles(u, d.AgentID) {
			return core.Denied
		}
		d.ToolArguments = core.JSON(p.Arguments)
	}
	if e := checkLab(tx, u, *d, c, false); e != nil {
		return e
	}
	if len(p.Memories) > 0 {
		d.MemoryRefs = core.JSON(p.Memories)
		d.MemoryCount = len(p.Memories)
		if _, e := a.recall(tx, actor, *d); e != nil {
			return e
		}
	}
	if c.Skill.Kind == "tool" {
		d.ToolName = c.Tool.Service + "/" + c.Tool.Remote
		if e := enforceGuard(tx, actor, *d, nil); e != nil {
			return e
		}
	}
	if c.Agent.RequiresReview {
		d.State = "pending"
	}
	if d.Kind == "data" {
		if p.SourceID == nil {
			p.SourceID = c.Agent.SourceID
		}
		if p.SourceID == nil || c.Agent.SourceID != nil && *c.Agent.SourceID != *p.SourceID {
			return core.Denied
		}
		v, err := loadActive(tx, *p.SourceID, u)
		if err != nil {
			return err
		}
		d.SourceID = p.SourceID
		d.ReleaseID = &v.release.ID
	} else if p.SourceID != nil {
		return core.Bad("当前技能不接受数据源")
	}
	if p.PreviousID != nil {
		if d.Kind != "data" && d.Kind != "chat" {
			return core.Bad("此技能不支持连续对话")
		}
		if err := a.validateChatSources(tx, actor, *d); err != nil {
			return err
		}
		if _, e := previousRun(tx, *d, *p.PreviousID); e != nil {
			return e
		}
	}
	return nil
}
func (a *App) startRun(r *request) (any, error) {
	var p runInput
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return a.submitEmployee(r, r.ID(), p, peerRef{})
}
func (a *App) submitEmployee(r *request, employee int64, p runInput, peer peerRef) (any, error) {
	if p.QuoteFragment != "" && (p.QuoteID == nil || utf8.RuneCountInString(p.QuoteFragment) > 2000 || strings.TrimSpace(p.QuoteFragment) == "") {
		return nil, core.Bad("请选择原回答中的片段，最多 2000 字")
	}
	if r.Token != nil && (p.Creation != nil || p.Effort != "" || p.ChangeModel || p.ReuseFiles || p.RouteModelID != nil || p.RouteFiles || len(p.Files) > 0 || len(p.Arguments) > 0 || len(p.Memories) > 0 || p.ThreadID != nil || p.OverrideID != nil || p.QuoteID != nil || p.ReplaceID != nil || p.PreviousID != nil) {
		return nil, core.Denied
	}
	p.Question = strings.TrimSpace(p.Question)
	if !jobID.MatchString(p.Key) || p.Question == "" || utf8.RuneCountInString(p.Question) > 4000 || strings.ContainsRune(p.Question, 0) || p.SourceID != nil && *p.SourceID <= 0 || p.PreviousID != nil && *p.PreviousID <= 0 {
		return nil, core.Bad("请输入有效的问题和请求标识")
	}
	if !a.limiter.Take("agent:"+r.Actor.Login, 30, time.Minute) {
		return nil, core.Fail(429, "发起过于频繁，请稍后再试")
	}
	for _, opt := range []*int64{p.ThreadID, p.QuoteID, p.ReplaceID, p.OverrideID} {
		if opt != nil && *opt <= 0 {
			return nil, core.Bad("无效的会话参数")
		}
	}
	files, err := preflightFiles(r.Actor, employee, p.Files, p.Consent)
	if err != nil {
		return nil, err
	}
	if p.ReuseFiles {
		if !p.Consent || p.ReplaceID == nil || p.ThreadID == nil || len(files) > 0 || !agentAllowed(r.Actor, employee, "ai:agent:attach") {
			return nil, core.Denied
		}
		var original AgentRun
		if e := r.DB.Where("id=? AND thread_id=? AND user_id=? AND user_revision=? AND agent_id=? AND state IN ('succeeded','failed') AND file_count>0", *p.ReplaceID, *p.ThreadID, r.Actor.ID, r.Actor.Revision, employee).First(&original).Error; e != nil {
			return nil, e
		}
		if _, _, e := a.authorizeRun(r.DB, r.Actor, original); e != nil {
			return nil, e
		}
		files, err = loadFiles(r.DB, original)
		if err != nil {
			return nil, err
		}
		for i := range files {
			files[i].ID = 0
			files[i].RunID = 0
		}
		p.RouteFiles = original.FileRoute != ""
	}
	p.checked = files
	var out AgentRun
	err = r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		u := r.Actor
		var d AgentRun
		if e := a.prepareRun(tx, u, employee, r.RID, p, &d); e != nil {
			return e
		}
		if p.Creation != nil {
			if e := requireFeature(tx, chatCreation, u.ID, 0); e != nil {
				return e
			}
		}
		if e := a.chooseCreation(u, &d, p); e != nil {
			return e
		}
		if r.Token == nil && d.Kind == "chat" && d.OverrideID == nil && d.FileCount == 0 && d.QuoteID == nil {
			if e := a.attachFacts(tx, u, &d); e != nil {
				return e
			}
		}
		if r.Token != nil {
			if !r.Token.permits(d) {
				return core.Denied
			}
			if e := r.tokenFresh(tx, true); e != nil {
				return e
			}
			d.TokenID = &r.Token.ID
			d.PeerTask = peer.ID
			d.PeerMessage = peer.Message
			d.PeerContext = peer.Context
		}
		// Serialize submissions by subject. Same key plus identical input is a replay.
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338110,?)", int32(u.ID)).Error; e != nil {
			return e
		}
		e := tx.Where("user_id=? AND public_key=?", u.ID, p.Key).First(&out).Error
		if e == nil {
			if out.PeerTask != d.PeerTask || out.PeerContext != d.PeerContext || out.PeerMessage != d.PeerMessage || out.ArtifactProvider != d.ArtifactProvider || out.ArtifactStamp != d.ArtifactStamp || out.ArtifactVoice != d.ArtifactVoice || idValue(out.TokenID) != idValue(d.TokenID) || out.ToolArguments != d.ToolArguments || out.QuoteFragment != d.QuoteFragment || out.Effort != d.Effort || out.FileRoute != d.FileRoute || out.FileStamp != d.FileStamp || idValue(out.OverrideID) != idValue(d.OverrideID) || idValue(out.QuoteID) != idValue(d.QuoteID) || idValue(out.ReplacedID) != idValue(d.ReplacedID) || p.ThreadID != nil && idValue(out.ThreadID) != *p.ThreadID || out.MemoryRefs != d.MemoryRefs || out.FlowRunID != nil || out.Delegation != "" || out.UserRevision != u.Revision || out.SkillID != d.SkillID || out.AgentRevision != d.AgentRevision || out.ModelRevision != d.ModelRevision || out.SkillRevision != d.SkillRevision || out.ProviderVersion != d.ProviderVersion || out.ToolRevision != d.ToolRevision || idValue(out.ReleaseID) != idValue(d.ReleaseID) || out.AgentID != d.AgentID || out.Question != p.Question || idValue(out.SourceID) != idValue(d.SourceID) || idValue(out.PreviousID) != idValue(p.PreviousID) {
				return core.Conflict
			}
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		var count int64
		if e = tx.Model(&AgentRun{}).Where("user_id=? AND state IN ('pending','queued','running')", u.ID).Count(&count).Error; e != nil {
			return e
		}
		if count >= 20 {
			return core.Fail(429, "待处理的请求已达到 20 条，请处理或取消后再试")
		}
		if r.Token == nil {
			if e = a.joinThread(tx, u, p, &d); e != nil {
				return e
			}
		}
		if r.Token == nil {
			if e := attachGrowth(tx, u, &d); e != nil {
				return e
			}
		}
		if e = a.applyApproval(tx, r, &d); e != nil {
			return e
		}
		if e = tx.Create(&d).Error; e != nil {
			return e
		}
		if e = saveFiles(tx, d, files); e != nil {
			return e
		}
		out = d
		return r.Audit(tx, "ai.run.submit", fmt.Sprintf("%s · #%d · %s", d.AgentName, d.ID, d.State))
	})
	return out, err
}

func previousRun(tx *gorm.DB, d AgentRun, id int64) (AgentRun, error) {
	var prior AgentRun
	e := tx.Where("user_id=? AND user_revision=? AND agent_id=? AND state='succeeded'", d.UserID, d.UserRevision, d.AgentID).First(&prior, id).Error
	if e != nil {
		return prior, e
	}
	if prior.Hidden {
		return prior, core.Conflict
	}
	if !matchingPrior(prior, d) {
		return prior, core.Conflict
	}
	return prior, nil
}
func matchingPrior(prior, d AgentRun) bool {
	// Only the same explicitly selected chat thread may span model profiles.
	// validateChatSources independently checks every distinct historic profile.
	if d.Kind == "chat" && d.ThreadID != nil && idValue(prior.ThreadID) == *d.ThreadID && idValue(prior.OverrideID) != idValue(d.OverrideID) {
		prior.OverrideID = d.OverrideID
		prior.ModelRevision = d.ModelRevision
		prior.ProviderVersion = d.ProviderVersion
	}
	return !(idValue(prior.EmbedID) != idValue(d.EmbedID) || idValue(prior.TokenID) != idValue(d.TokenID) || prior.Delegation != d.Delegation || idValue(prior.BoardID) != idValue(d.BoardID) || idValue(prior.OverrideID) != idValue(d.OverrideID) || prior.MemoryRefs != d.MemoryRefs || idValue(prior.FlowRunID) != idValue(d.FlowRunID) || (prior.SkillID != 0 && d.SkillID != 0 && prior.SkillID != d.SkillID) || prior.Kind != d.Kind || prior.SkillName != d.SkillName || prior.ProviderVersion != d.ProviderVersion || prior.AgentRevision != d.AgentRevision || prior.ModelRevision != d.ModelRevision || prior.SkillRevision != d.SkillRevision || idValue(prior.SourceID) != idValue(d.SourceID) || idValue(prior.ReleaseID) != idValue(d.ReleaseID))
}

type runSummary struct {
	WorkspaceReview obj    `json:"workspaceReview,omitempty" gorm:"-"`
	Action          string `json:"action,omitempty" gorm:"-"`
	CanReuse        bool   `json:"canReuse,omitempty"`
	Arguments       string `json:"arguments,omitempty"`
	AgentRun        `gorm:"embedded"`
	UserName        string `json:"userName"`
	Department      string `json:"department"`
	Input           string `json:"input,omitempty"`
	Execution       string `json:"execution,omitempty"`
	Login           string `json:"login,omitempty"`
	CanReview       bool   `json:"canReview"`
}

func (a *App) runs(r *request) (any, error)    { return a.runList(r, false) }
func (a *App) reviews(r *request) (any, error) { return a.runList(r, true) }
func (a *App) runList(r *request, review bool) (any, error) {
	all := !review && r.Query("all") == "1"
	if all && !r.Actor.Can("ai:run:inspect") {
		return nil, core.Denied
	}
	q := r.DB.Table("ai_runs a").Where("a.flow_run_id IS NULL").Joins("JOIN users u ON u.id=a.user_id")
	if review {
		q = q.Where("a.state='pending' AND u.active AND NOT u.must_change AND u.revision=a.user_revision AND a.created_at>now()-interval '24 hours'")
		if !r.Actor.Admin() {
			q = q.Where("u.dept=? AND u.role<>'admin'", r.Actor.Dept)
		}
	} else if !all {
		q = q.Where("a.board_id IS NULL")
		q = q.Where("a.user_id=? AND a.user_revision=?", r.Actor.ID, r.Actor.Revision)
	}
	// Apply the employee allowlist before LIMIT. Unrelated jobs cannot
	// crowd eligible reviews out of the queue or expose other employee names.
	if review || all {
		code := "ai:run:inspect"
		if review {
			code = "ai:review:view"
		}
		q = filterEmployees(q, r.Actor, code, "a.agent_id")
	}
	if state := r.Query("state"); !review && state != "" {
		q = q.Where("a.state=?", state)
	}
	if agentID := r.Query("agentId"); agentID != "" {
		if !regexp.MustCompile("^[1-9][0-9]{0,17}$").MatchString(agentID) {
			return nil, core.Bad("员工编号无效")
		}
		q = q.Where("a.agent_id=?", agentID)
	}
	// A run listing never includes prompt text or result payloads. Reviewers
	// receive the submitted input only for eligible, current pending requests.
	cols := "a.id,a.shared_count,a.personal_skill_id,a.study_id,a.agent_id,a.agent_name,a.model_name,a.tool_revision,a.skill_id,a.phase,a.switched,a.skill_name,a.kind,a.user_id,a.user_revision,a.agent_revision,a.model_revision,a.skill_revision,a.state,a.started_at,a.created_at,a.updated_at,a.ended_at,a.reviewed_at,a.review_by,a.request_id,a.release_id,a.source_id,a.previous_id,u.name AS user_name,u.dept AS department"
	if review {
		cols += ",a.artifact_provider,a.artifact_kind,a.artifact_voice,a.drill_row,a.drill_group,a.thread_id,a.embed_id,a.token_id,a.delegation,a.board_id,a.memory_refs,a.tool_arguments AS arguments,a.file_count,a.quote_id,a.question AS input,a.execution_input AS execution,a.tool_name,u.login AS login"
	}
	if !all {
		cols += ",a.detail,a.reason"
	}
	var rows []runSummary
	if e := q.Select(cols).Order("a.id DESC").Limit(150).Scan(&rows).Error; e != nil {
		return nil, e
	}
	out := []runSummary{}
	for _, row := range rows {
		if review {
			if !agentAllowed(r.Actor, row.AgentID, "ai:review:view") {
				continue
			}
			if alias, _, ok := strings.Cut(row.ToolName, "/"); ok {
				if ext := a.services().MCP[alias].Extension; ext.IsAction() {
					row.Action = ext.Protocol
					if ext.Workspace != nil {
						inspect := r.Actor.Can("ai:skill:view") || agentAllowed(r.Actor, row.AgentID, "ai:tool:package")
						row.WorkspaceReview = reviewWorkspace(r.DB, row, ext.Workspace, inspect)
					}
				}
			}
			row.CanReuse = row.UserID != r.Actor.ID && a.reusable(row.AgentRun) && agentAllowed(r.Actor, row.AgentID, "ai:review:grant")
			row.CanReview = row.UserID != r.Actor.ID && agentAllowed(r.Actor, row.AgentID, "ai:review:decide")
		}
		out = append(out, row)
	}
	return out, nil
}
func (a *App) run(r *request) (any, error) {
	var d AgentRun
	if e := r.DB.Where("flow_run_id IS NULL AND board_id IS NULL AND user_id=? AND user_revision=?", r.Actor.ID, r.Actor.Revision).First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	if r.Token != nil && idValue(d.TokenID) != r.Token.ID {
		return nil, core.Denied
	}
	_, u, e := a.authorizeRun(r.DB, r.Actor, d)
	if e != nil {
		return nil, e
	}
	result := obj{"run": d, "question": d.Question}
	if d.State != "succeeded" {
		return result, nil
	}
	var answer aiAnswer
	if e = json.Unmarshal([]byte(d.Output), &answer); e != nil {
		return nil, e
	}
	if e = a.verifyAnswer(r.Ctx(), r.DB, u, d, answer); e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "ai.run.read", fmt.Sprintf("%s · #%d", d.AgentName, d.ID)); e != nil {
		return nil, e
	}
	result["answer"] = answer
	return result, store.Fresh(r.DB, u)
}
func (a *App) cancelRun(r *request) (any, error) { return a.cancelEmployee(r, r.ID()) }
func (a *App) cancelEmployee(r *request, id int64) (any, error) {
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		q := tx.Model(&AgentRun{})
		if r.Token != nil {
			if err := r.tokenFresh(tx, true); err != nil {
				return err
			}
			q = q.Where("token_id=? AND peer_task<>''", r.Token.ID)
		}
		res := q.Where("flow_run_id IS NULL AND board_id IS NULL AND id=? AND user_id=? AND user_revision=? AND state IN ('queued','pending','running')", id, r.Actor.ID, r.Actor.Revision).Updates(obj{"state": "cancelled", "detail": "已由发起人取消", "ended_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "ai.run.cancel", fmt.Sprint(id))
	})
	if err == nil {
		a.abortRun(id)
	}
	return obj{"ok": true}, err
}
func (a *App) review(r *request) (any, error) {
	return a.reviewSelected(r, r.ID(), nil)
}
func (a *App) reviewSelected(r *request, id int64, check func(*gorm.DB, AgentRun) error) (any, error) {
	var p struct {
		Reuse    *approvalOption `json:"reuse,omitempty"`
		Decision string          `json:"decision"`
		Reason   string          `json:"reason"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !slices.Contains([]string{"approve", "reject"}, p.Decision) || p.Reason != "" && !core.Text(p.Reason, 240) || p.Decision == "reject" && p.Reason == "" {
		return nil, core.Bad("驳回时请填写理由，最多 240 字")
	}
	err := r.manage(func(tx *gorm.DB) error {
		var d AgentRun
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, id).Error; e != nil {
			return e
		}
		if check != nil {
			if p.Reuse != nil || p.Reason == "" {
				return core.Bad("门户审批仅限本次，请填写意见")
			}
			if e := check(tx, d); e != nil {
				return e
			}
		}
		if d.State != "pending" || time.Since(d.CreatedAt) >= 24*time.Hour {
			return core.Conflict
		}
		if r.Actor.ID == d.UserID || !agentAllowed(r.Actor, d.AgentID, "ai:review:decide") {
			return core.Denied
		}
		var u store.User
		if e := tx.First(&u, d.UserID).Error; e != nil {
			return e
		}
		if !r.Actor.Admin() && (u.Dept != r.Actor.Dept || u.Admin()) {
			return core.Denied
		}
		if e := access.Resolve(tx, &u.Actor); e != nil {
			return e
		}
		if _, _, e := a.authorizeRunDecision(tx, u.Actor, d, p.Decision == "reject"); e != nil {
			return e
		}
		now := time.Now()
		if p.Reuse != nil {
			if p.Decision != "approve" || p.Reason == "" {
				return core.Bad("复用审批需批准并填写意见")
			}
			if e := a.issueApproval(tx, r, d, u.Actor, *p.Reuse); e != nil {
				return e
			}
		}
		updates := obj{"review_by": r.Actor.ID, "reviewed_at": now, "reason": p.Reason, "state": "queued"}
		if p.Decision == "reject" {
			updates["state"] = "rejected"
			updates["ended_at"] = now
		}
		if e := tx.Model(&d).Updates(updates).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.review."+p.Decision, fmt.Sprintf("%s · #%d", d.AgentName, d.ID))
	})
	return obj{"ok": true}, err
}
