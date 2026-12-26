package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/data"
	"zhiheng/internal/store"
)

// A BI request cannot supply an endpoint, API key, model name or custom
// prompt. Explicit selection is restricted to already active text profiles.
type biSelection struct {
	ModelID      int64 `json:"modelId"`
	ConfirmCloud bool  `json:"confirmCloud"`
}
type biOption struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CloudDemo bool   `json:"cloudDemo"`
}

func (a *App) biProfile(u core.Actor, p modelProfile) (biOption, modelTarget, bool) {
	demo := p.Provider == "codex_demo"
	if !p.Active || p.Provider == "local" || (demo && (!a.Cfg.Demo || a.Cfg.PublicNetwork)) ||
		(!u.Can("ai:model:test") && !demo) {
		return biOption{}, modelTarget{}, false
	}
	m, e := a.resolveModel(p)
	if e != nil || m.Endpoint == "" {
		return biOption{}, modelTarget{}, false
	}
	return biOption{p.ID, p.Name, demo}, modelTarget{p.Provider, m}, true
}

func (a *App) biModels(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	items := []biOption{}
	if s := a.services().Model; s.Endpoint != "" {
		items = append(items, biOption{0, "默认模型 · " + s.Name, false})
	}
	var list []modelProfile
	if e := r.DB.Where("active").Order("id").Find(&list).Error; e != nil {
		return nil, e
	}
	for _, p := range list {
		if opt, _, ok := a.biProfile(r.Actor, p); ok {
			items = append(items, opt)
		}
	}
	return items, nil
}

func (a *App) biSession(r *request, config biSelection) (modelSession, string, error) {
	var empty modelSession
	if r.Token != nil || config.ModelID < 0 {
		return empty, "", core.Denied
	}
	if config.ModelID == 0 {
		session := a.defaultSession(r.Actor, "data")
		if session.primary().Endpoint == "" {
			return empty, "", core.Bad("尚未配置默认模型，请选择可用的报表模型")
		}
		return session, session.primary().Name, nil
	}
	var p modelProfile
	if e := r.DB.Where("active").First(&p, config.ModelID).Error; e != nil {
		return empty, "", e
	}
	opt, target, ok := a.biProfile(r.Actor, p)
	if !ok {
		return empty, "", core.Denied
	}
	if opt.CloudDemo && !config.ConfirmCloud {
		return empty, "", core.Bad("仅可使用合成数据，请先确认使用云端 GPT 演示额度")
	}
	// A selected provider is never silently replaced by another destination.
	return modelSession{app: a, user: r.Actor, targets: []modelTarget{target}, kind: "data"}, opt.Name, nil
}

func (a *App) understand(r *request) (any, error) {
	if r.Token != nil || !r.Actor.MayManage(r.ID(), "data:source:preview") || !r.Actor.MayManage(r.ID(), "data:metric:security") {
		return nil, core.Denied
	}
	var req struct {
		biSelection
		Revision        int64  `json:"revision"`
		Hint            string `json:"hint"`
		IncludeComments bool   `json:"includeComments"`
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	req.Hint = strings.TrimSpace(req.Hint)
	if req.Hint != "" && !core.Text(req.Hint, 500) {
		return nil, core.Bad("请用 500 字以内的单行文字补充业务背景")
	}
	if !a.limiter.Take("modeling:"+r.Actor.Login, 8, time.Minute) {
		return nil, core.Fail(429, "分析过于频繁，请稍后重试")
	}
	var src store.Source
	if e := r.DB.First(&src, r.ID()).Error; e != nil {
		return nil, e
	}
	if src.Revision != req.Revision {
		return nil, core.Conflict
	}
	session, name, e := a.biSession(r, req.biSelection)
	if e != nil {
		return nil, e
	}
	var prior core.Spec
	if e = json.Unmarshal([]byte(src.Draft), &prior); e != nil {
		return nil, e
	}
	var snapshot store.Snapshot
	if e = r.DB.Where("source_id=?", src.ID).First(&snapshot, src.SnapshotID).Error; e != nil {
		return nil, e
	}
	snap, e := data.Parse(snapshot.Payload)
	if e != nil {
		return nil, e
	}
	if core.JSON(snap.Columns) != src.Columns {
		return nil, core.Conflict
	}
	var metadata []data.CatalogEntry
	var metadataWarning string
	if src.Kind != "csv" {
		in, err := data.FromConfig(src.Connection)
		if err != nil {
			return nil, err
		}
		page, err := a.readCatalog(r.Ctx(), data.CatalogRequest{Kind: in.Kind, Alias: in.Alias, Schema: in.Schema, Table: in.Table})
		if err != nil || page.Limited || len(page.Entries) == 0 {
			metadataWarning = "数据库目录无法完整读取，仅根据已保存快照建模。"
		} else {
			metadata = page.Entries
			if !req.IncludeComments {
				for i := range metadata {
					metadata[i].Comment = ""
				}
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Ctx(), 36*time.Second)
	defer cancel()
	result, e := agent.Understand(ctx, session, snap, src.Name, req.Hint, prior, metadata)
	if metadataWarning != "" {
		result.Warnings = append(result.Warnings, metadataWarning)
	}
	if e != nil {
		return nil, e
	}
	if e = store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	var n int64
	if e = r.DB.Model(&store.Source{}).Where("id=? AND revision=? AND snapshot_id=?", src.ID, src.Revision, src.SnapshotID).Count(&n).Error; e != nil {
		return nil, e
	}
	if n != 1 {
		return nil, core.Conflict
	}
	return obj{"proposal": result, "revision": src.Revision, "model": name}, r.Audit(r.DB, "source.understand", fmt.Sprintf("%s · %s · %d 个候选指标", src.Name, name, len(result.Spec.Metrics)))
}
