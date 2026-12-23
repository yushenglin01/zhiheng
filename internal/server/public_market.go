package server

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"zhiheng/internal/core"
)

var marketPart = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)
var marketVersion = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,47}$`)
var marketHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

type publicRef struct {
	Owner   string `json:"owner"`
	Slug    string `json:"slug"`
	Version string `json:"version"`
}
type publicListing struct {
	publicRef
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Downloads int64  `json:"downloads"`
}
type publicFile struct {
	Script  bool   `json:"script,omitempty"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Content string `json:"content,omitempty"`
}
type publicPreview struct {
	publicRef
	Name     string       `json:"name"`
	License  string       `json:"license"`
	Status   string       `json:"status"`
	Warnings bool         `json:"warnings"`
	Files    []publicFile `json:"files"`
	Document string       `json:"document"`
	Prompt   string       `json:"prompt"`
	Digest   string       `json:"digest"`
}

func (ref publicRef) valid() bool {
	return marketPart.MatchString(ref.Owner) && marketPart.MatchString(ref.Slug) && (ref.Version == "" || marketVersion.MatchString(ref.Version))
}

func (a *App) publicMarketRoutes(g *gin.RouterGroup) {
	g.GET("/market/public/status", a.wrap("ai:skill:public", func(r *request) (any, error) {
		return obj{"enabled": a.publicEnabled(r)}, nil
	}))
	g.POST("/market/public/search", a.wrap("ai:skill:public", a.publicSearch))
	g.POST("/market/public/preview", a.wrap("ai:skill:public", a.previewPublic))
	g.POST("/market/public/install", a.wrap("ai:skill:create", a.installPublic))
}
func (a *App) publicEnabled(r *request) bool {
	return r.Token == nil && a.spaceID == 0 && a.toolWorker != nil && a.Cfg.Services.ToolWorker.Market && r.Actor.Can("ai:skill:public")
}
func (a *App) allowPublic(r *request) error {
	if !a.publicEnabled(r) {
		return core.Denied
	}
	if !a.limiter.Take("public-market:"+r.Actor.Login, 24, time.Minute) {
		return core.Fail(429, "公共市场请求过于频繁，请稍后重试")
	}
	return nil
}
func (a *App) publicSearch(r *request) (any, error) {
	if e := a.allowPublic(r); e != nil {
		return nil, e
	}
	var p struct {
		Query string `json:"query"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	p.Query = strings.TrimSpace(p.Query)
	if p.Query != "" && !core.Text(p.Query, 100) {
		return nil, core.Bad("请输入 100 字内的公开搜索词")
	}
	var rows []publicListing
	if err := a.toolWorker.call(r.Ctx(), "market_search", p, 24, &rows); err != nil {
		return nil, err
	}
	out := []publicListing{}
	for _, row := range rows {
		if row.valid() && len(out) < 12 {
			out = append(out, row)
		}
	}
	return out, nil
}

// Scripts are inert files until a separately approved sandbox job. Never
// install hooks, environment variables, tools or credentials.
func (v *publicPreview) verify(requested publicRef) error {
	mismatch := core.Fail(409, "技能来源、版本或文件校验不一致，请重新预览")
	if !v.valid() || v.Owner != requested.Owner || v.Slug != requested.Slug || v.Version == "" || (requested.Version != "" && v.Version != requested.Version) ||
		v.Status != "clean" || len(v.Files) > 300 || len(v.Document) > 65536 || !utf8.ValidString(v.Document) || strings.ContainsRune(v.Document, 0) {
		return mismatch
	}
	paths := map[string]bool{}
	extra, scripts := 0, 0
	for _, f := range v.Files {
		if !core.Text(f.Path, 400) || paths[f.Path] || f.Size < 0 || !marketHash.MatchString(f.SHA256) {
			return mismatch
		}
		if f.Script != (scriptFile(f.Path) && f.Content != "") {
			return mismatch
		}
		paths[f.Path] = true
		content := f.Content
		if f.Path == "SKILL.md" {
			if content != "" {
				return mismatch
			}
			content = v.Document
		} else if content != "" && scriptFile(f.Path) {
			scripts++
			if scripts > 4 || len(content) > 16384 || strings.ContainsRune(content, 0) {
				return mismatch
			}
		} else if content != "" {
			extra++
			if extra > 3 || !safeSkillPath(f.Path) || !strings.HasPrefix(f.Path, "references/") && !strings.HasPrefix(f.Path, "templates/") || !strings.HasSuffix(f.Path, ".md") && !strings.HasSuffix(f.Path, ".txt") || len(content) > 12000 || strings.ContainsRune(content, 0) {
				return mismatch
			}
		} else {
			continue
		}
		if f.Size != int64(len(content)) || f.SHA256 != tokenHash(content) {
			return mismatch
		}
	}
	if !paths["SKILL.md"] {
		return mismatch
	}
	// Strip the front matter as inert text, without parsing third-party YAML.
	doc := strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(v.Document, "\ufeff"), "\r\n", "\n"))
	if strings.HasPrefix(doc, "---\n") {
		_, body, ok := strings.Cut(doc[4:], "\n---\n")
		if !ok {
			return core.Bad("无法区分技能描述和正文，请检查原始文档")
		}
		doc = strings.TrimSpace(body)
	}
	if doc == "" {
		return core.Bad("技能未提供文本指令")
	}
	v.Prompt = doc
	v.Digest = tokenHash(core.JSON([]any{v.publicRef, v.License, v.Status, v.Warnings, v.Files}))
	return nil
}

func (a *App) fetchPublic(r *request, ref publicRef) (publicPreview, error) {
	var v publicPreview
	if !ref.valid() {
		return v, core.Bad("请从公共市场选择技能与发布者")
	}
	if e := a.toolWorker.call(r.Ctx(), "market_preview", ref, 44, &v); e != nil {
		return v, e
	}
	if e := v.verify(ref); e != nil {
		return v, e
	}
	return v, nil
}
func (a *App) previewPublic(r *request) (any, error) {
	if e := a.allowPublic(r); e != nil {
		return nil, e
	}
	var p publicRef
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return a.fetchPublic(r, p)
}

type publicInstall struct {
	publicRef
	Digest        string   `json:"digest"`
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	Prompt        string   `json:"prompt"`
	Reviewed      bool     `json:"reviewed"`
	References    []string `json:"references"`
	Scripts       []string `json:"scripts"`
	ReviewScripts bool     `json:"reviewScripts"`
}

func (p publicInstall) skill(v publicPreview) (skill, error) {
	var s skill
	if !p.Reviewed || p.Version == "" || p.publicRef != v.publicRef || p.Digest != v.Digest || !marketHash.MatchString(p.Digest) {
		return s, core.Conflict
	}
	if !identifier.MatchString(p.Code) || !core.Text(p.Name, 48) || strings.TrimSpace(p.Prompt) == "" || !strings.Contains(v.Prompt, p.Prompt) {
		return s, core.Bad("请检查安装名称、编码与选择的原文")
	}
	note := fmt.Sprintf("ClawHub @%s/%s · v%s", v.Owner, v.Slug, v.Version)
	s = skill{Definition: Definition{Code: p.Code, Name: p.Name, Note: note, Revision: 1, Active: false}, Kind: "chat", Template: "{{question}}", Prompt: p.Prompt}
	// README is stored for provenance only. It never enters model context.
	s.Bundle.Files = map[string]string{"README.md": fmt.Sprintf("%s\nhttps://clawhub.ai/%s/skills/%s\nLicense: %s\nManifest SHA-256: %s\n", note, v.Owner, v.Slug, v.License, v.Digest)}
	if len(p.Scripts) > 4 || len(p.Scripts) > 0 && !p.ReviewScripts {
		return s, core.Bad("请逐份查看脚本源码并确认保存")
	}
	for _, name := range p.Scripts {
		if _, ok := s.Bundle.Files[name]; ok || !scriptFile(name) {
			return s, core.Denied
		}
		for _, f := range v.Files {
			if f.Path == name && f.Content != "" && tokenHash(f.Content) == f.SHA256 {
				s.Bundle.Files[name] = f.Content
			}
		}
		if _, ok := s.Bundle.Files[name]; !ok {
			return s, core.Denied
		}
	}
	if len(p.References) > 3 {
		return s, core.Denied
	}
	chars := 0
	for _, name := range p.References {
		if scriptFile(name) {
			return s, core.Denied
		}
		if _, ok := s.Bundle.Files[name]; ok {
			return s, core.Denied
		}
		for _, file := range v.Files {
			if file.Path == name && file.Content != "" {
				s.Bundle.Files[name] = file.Content
				chars += utf8.RuneCountInString("\n资料 " + name + "\n" + file.Content)
			}
		}
		if _, ok := s.Bundle.Files[name]; !ok {
			return s, core.Denied
		}
	}
	if chars > 4000 {
		return s, core.Bad("参考文本过长，请减少勾选的资料")
	}
	if e := validateSkill(&s); e != nil {
		return s, e
	}
	return s, s.Bundle.valid()
}
func (a *App) installPublic(r *request) (any, error) {
	if e := a.allowPublic(r); e != nil {
		return nil, e
	}
	var p publicInstall
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !p.Reviewed || !marketHash.MatchString(p.Digest) || p.Version == "" || !identifier.MatchString(p.Code) || !core.Text(p.Name, 48) {
		return nil, core.Bad("请预览技能，核对名称和编码后确认安装")
	}
	v, e := a.fetchPublic(r, p.publicRef)
	if e != nil {
		return nil, e
	}
	s, e := p.skill(v)
	if e != nil {
		return nil, e
	}
	err := r.manage(func(tx *gorm.DB) error {
		if e := tx.Create(&s).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.market.public.install", s.Code+" · "+s.Note+" · "+v.Digest)
	})
	return s, err
}
