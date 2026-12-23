package server

import (
	"encoding/json"
	"gorm.io/gorm"
	"slices"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type contextUsage struct {
	Summarized int  `json:"summarized"`
	Recent     int  `json:"recent"`
	Reused     bool `json:"reused"`
}

// The predecessor relation is immutable. Walk it once rather than doing one
// round trip per turn. Strictly decreasing IDs prevent cycles on legacy data.
const ancestors = `WITH RECURSIVE chain(id,previous_id) AS (
 SELECT id,previous_id FROM ai_runs WHERE id=?
 UNION ALL SELECT p.id,p.previous_id FROM ai_runs p JOIN chain c ON p.id=c.previous_id AND p.id<c.id
) `

func (a *App) validateChatSources(db *gorm.DB, u core.Actor, d AgentRun) error {
	if d.Kind != "chat" {
		if d.FileRoute != "" {
			return core.Denied
		}
		return nil
	}
	seen := map[string]bool{}
	check := func(r AgentRun) error {
		if _, e := readGrowth(db, u, r); e != nil {
			return e
		}
		if r.ID != d.ID && r.FactCount > 0 {
			if _, e := a.recallFacts(db, u, r); e != nil {
				return e
			}
		}
		if r.FileCount > 0 {
			if !agentAllowed(u, r.AgentID, "ai:agent:attach") {
				return core.Denied
			}
			if r.ID > 0 {
				// Re-authorize file provenance without returning file bodies to a model.
				var files []messageFile
				if err := db.Raw(`SELECT name,mime,extracted,digest FROM ai_files WHERE owner_id=? AND run_id=?
      AND size_bytes=octet_length(content) AND encode(sha256(content),'hex')=digest ORDER BY id`, r.UserID, r.ID).Scan(&files).Error; err != nil {
					return err
				}
				if len(files) != r.FileCount || filesStamp(files) != r.FileStamp {
					return core.Denied
				}
			}
		}
		if r.FileRoute != "" && !seen[r.FileRoute] {
			if _, err := a.authorizedRoute(db, u, r); err != nil {
				return err
			}
			seen[r.FileRoute] = true
		}
		return nil
	}
	if err := check(d); err != nil {
		return err
	}
	if d.PreviousID == nil {
		return nil
	}
	var history []AgentRun
	if err := db.Raw(ancestors+`SELECT r.id,r.thread_id,r.previous_id,r.user_id,r.user_revision,r.agent_id,r.agent_revision,r.model_revision,
   r.skill_id,r.skill_name,r.skill_revision,r.kind,r.provider_version,r.delegation,r.board_id,r.embed_id,r.token_id,r.override_id,
   r.memory_refs,r.fact_refs,r.fact_count,r.shared_count,r.personal_skill_id,r.growth_refs,r.study_id,r.flow_run_id,r.source_id,r.release_id,r.file_stamp,r.file_count,r.file_route
 FROM chain c JOIN ai_runs r ON r.id=c.id LEFT JOIN ai_threads t ON t.id=r.thread_id
 WHERE NOT r.hidden AND r.state='succeeded' AND (r.thread_id IS NULL OR t.state<>'trash') ORDER BY r.id DESC`, *d.PreviousID).Scan(&history).Error; err != nil {
		return err
	}
	next := d.PreviousID
	profiles := map[int64]workerConfig{}
	quoteFound := d.QuoteID == nil
	for _, r := range history {
		if r.ID != idValue(next) || r.UserID != u.ID || r.UserRevision != u.Revision || r.AgentID != d.AgentID {
			return core.Denied
		}
		if !matchingPrior(r, d) {
			return core.Conflict
		}
		if idValue(r.OverrideID) != idValue(d.OverrideID) {
			key := idValue(r.OverrideID)
			c, ok := profiles[key]
			if !ok {
				var e error
				c, _, e = a.resolveWithOverride(db, u, d.AgentID, d.SkillID, r.OverrideID)
				if e != nil {
					return e
				}
				profiles[key] = c
			}
			if c.Model.Revision != r.ModelRevision || c.providerStamp() != r.ProviderVersion {
				return core.Conflict
			}
		}
		if err := check(r); err != nil {
			return err
		}
		if r.ID == idValue(d.QuoteID) {
			quoteFound = true
		}
		next = r.PreviousID
	}
	if next != nil || !quoteFound {
		return core.Denied
	}
	return nil
}

func loadConversation(db *gorm.DB, d AgentRun, c workerConfig, in *agent.ChatInput, out *aiAnswer) error {
	if d.PreviousID == nil {
		return nil
	}
	var rows []struct {
		ID                             int64
		Question, Output, HistoryCache string
	}
	// Older, intermediate pairs need only an ID for the rolling extract.
	if e := db.Raw(ancestors+`SELECT r.id,
 CASE WHEN c.previous_id IS NULL OR c.n<=14 THEN r.execution_input ELSE '' END AS question,
 CASE WHEN c.previous_id IS NULL OR c.n<=14 THEN r.output ELSE '' END AS output,
 CASE WHEN c.n=1 THEN r.history_cache ELSE '' END AS history_cache
 FROM (SELECT *,row_number() OVER (ORDER BY id DESC) AS n FROM chain) c JOIN ai_runs r ON r.id=c.id ORDER BY r.id DESC`, *d.PreviousID).Scan(&rows).Error; e != nil {
		return e
	}
	if len(rows) == 0 {
		return core.Conflict
	}
	var old agent.Earlier
	if rows[0].HistoryCache != "" && json.Unmarshal([]byte(rows[0].HistoryCache), &old) != nil {
		return core.Conflict
	}
	turns := make([]agent.TimelineTurn, 0, len(rows))
	for _, r := range rows {
		var v aiAnswer
		if r.Output != "" && json.Unmarshal([]byte(r.Output), &v) != nil {
			return core.Conflict
		}
		turns = append(turns, agent.TimelineTurn{ID: r.ID, Turn: agent.Turn{Question: r.Question, Answer: v.Text}})
	}
	slices.Reverse(turns)
	services := make([]config.ModelService, 0, len(c.Services))
	for _, s := range c.Services {
		services = append(services, s.Config)
	}
	early, reused, err := agent.Window(in, services, turns, old)
	if err != nil {
		return err
	}
	if early.Turns > 0 {
		out.historyCache = core.JSON(early)
		out.Context = &contextUsage{early.Turns, len(in.History), reused}
	}
	return nil
}
