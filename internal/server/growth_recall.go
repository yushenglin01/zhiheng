package server

import (
	"encoding/json"
	"slices"
	"strings"

	"gorm.io/gorm"
	"zhiheng/internal/core"
)

type growthContext struct {
	Notes []reference `json:"notes,omitempty"`
	Skill *reference  `json:"skill,omitempty"`
}
type growthItem struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	Name string `json:"name,omitempty"`
	Body string `json:"body"`
}

func relevantNotes(rows []sharedNote, question string, opts growthOptions, t team) []reference {
	question = strings.ToLower(question)
	refs := []reference{}
	// Rows arrive newest first. Prefer explicit keyword matches over defaults.
	for _, specific := range []bool{true, false} {
		for _, n := range rows {
			if n.Scope == "team" {
				if !opts.TeamRecall || t.ID == 0 || idValue(n.TeamID) != t.ID || n.TeamRevision != t.Revision {
					continue
				}
			} else if !opts.Recall {
				continue
			}
			if (n.Keyword != "") != specific || specific && !strings.Contains(question, strings.ToLower(n.Keyword)) {
				continue
			}
			refs = append(refs, reference{n.ID, n.Revision})
			if len(refs) == 4 {
				return refs
			}
		}
	}
	return refs
}

func growthTeam(db *gorm.DB, u core.Actor, d AgentRun) (team, error) {
	var t team
	if !u.Can("ai:team:view") {
		return t, nil
	}
	q := formedTeams(db).Where("id IN (SELECT team_id FROM ai_team_seats WHERE agent_id=?)", d.AgentID)
	if d.BoardID != nil {
		q = q.Where("id IN (SELECT team_id FROM ai_boards WHERE id=? AND owner_id=? AND kind='team')", *d.BoardID, u.ID)
	}
	if e := q.Limit(1).Find(&t).Error; e != nil {
		return team{}, e
	}
	if !canReadTeamMemory(u, t) || t.Config.member(d.AgentID).AgentID == 0 {
		return team{}, nil
	}
	return t, nil
}

func attachGrowth(tx *gorm.DB, u core.Actor, d *AgentRun) error {
	if d.Kind != "chat" || d.TokenID != nil || d.FlowRunID != nil || d.EmbedID != nil || d.OverrideID != nil || d.FileCount > 0 || d.QuoteID != nil || d.ArtifactKind != "" || d.Delegation != "" && d.Delegation != "ai:team:run" || d.PlanRole == "staff" || d.PlanRole == "dispatch" || d.PlanRole == studyRole {
		return nil
	}
	if !agentAllowed(u, d.AgentID, memoryCode) && !canStudy(u, d.AgentID) {
		return nil
	}
	o, e := currentGrowth(tx, u)
	if e != nil {
		return e
	}
	var refs growthContext
	if (o.Recall || o.TeamRecall) && agentAllowed(u, d.AgentID, memoryCode) {
		var t team
		teams := []int64{}
		if o.TeamRecall {
			if t, e = growthTeam(tx, u, *d); e != nil {
				return e
			}
			if t.ID > 0 {
				teams = append(teams, t.ID)
			}
		}
		var rows []sharedNote
		if e := roleNotes(tx, u.ID, teams).Order("updated_at DESC,id DESC").Find(&rows).Error; e != nil {
			return e
		}
		refs.Notes = relevantNotes(rows, d.Question, o, t)
	}
	if o.Learn && canStudy(u, d.AgentID) && d.BoardID == nil {
		pattern := repeatPattern(d.Question)
		if pattern != "" {
			var entries []personalSkill
			if e := matchesScope(tx, *d).Where("state='active'").Order("id DESC").Find(&entries).Error; e != nil {
				return e
			}
			for _, s := range entries {
				if similarWork(pattern, s.Pattern) && studySources(tx, s) {
					refs.Skill = &reference{s.ID, s.Revision}
					d.PersonalSkillID = s.ID
					break
				}
			}
		}
	}
	if len(refs.Notes) > 0 || refs.Skill != nil {
		d.GrowthRefs = core.JSON(refs)
		d.SharedCount = len(refs.Notes)
	}
	return nil
}

func readGrowth(db *gorm.DB, u core.Actor, d AgentRun) ([]growthItem, error) {
	if d.GrowthRefs == "" && d.StudyID == 0 && d.SharedCount == 0 && d.PersonalSkillID == 0 {
		return nil, nil
	}
	if d.UserID != u.ID || d.UserRevision != u.Revision || d.Kind != "chat" || d.TokenID != nil || d.EmbedID != nil || d.FlowRunID != nil {
		return nil, core.Denied
	}
	o, e := currentGrowth(db, u)
	if e != nil {
		return nil, e
	}
	if d.StudyID != 0 {
		if d.PlanRole != studyRole || !o.Learn || !canStudy(u, d.AgentID) {
			return nil, core.Denied
		}
		var s personalSkill
		if e := matchesScope(db, d).Where("id=? AND study_run=? AND state<>'removed'", d.StudyID, d.ID).First(&s).Error; e != nil {
			return nil, e
		}
		if !studySources(db, s) {
			return nil, core.Denied
		}
		return nil, nil
	}
	var refs growthContext
	if json.Unmarshal([]byte(d.GrowthRefs), &refs) != nil || len(refs.Notes) != d.SharedCount || d.SharedCount > 4 || (refs.Skill == nil) != (d.PersonalSkillID == 0) {
		return nil, core.Denied
	}
	var out []growthItem
	for _, ref := range refs.Notes {
		if !agentAllowed(u, d.AgentID, memoryCode) {
			return nil, core.Denied
		}
		var n sharedNote
		if e := db.Where("id=? AND revision=? AND (expires_at IS NULL OR expires_at>now())", ref.ID, ref.Revision).First(&n).Error; e != nil {
			return nil, e
		}
		if n.Scope == "team" {
			t, e := growthTeam(db, u, d)
			if e != nil {
				return nil, e
			}
			if !o.TeamRecall || t.ID == 0 || t.ID != idValue(n.TeamID) || n.TeamRevision != t.Revision {
				return nil, core.Denied
			}
		} else if !o.Recall || n.Scope != "global" && (n.Scope != "personal" || n.OwnerID != u.ID) {
			return nil, core.Denied
		}
		out = append(out, growthItem{Kind: n.Scope, ID: n.ID, Body: n.Body})
	}
	if ref := refs.Skill; ref != nil {
		if ref.ID != d.PersonalSkillID || !canStudy(u, d.AgentID) || !o.Learn {
			return nil, core.Denied
		}
		var s personalSkill
		if e := matchesScope(db, d).Where("state='active' AND id=? AND revision=?", ref.ID, ref.Revision).First(&s).Error; e != nil {
			return nil, e
		}
		if !studySources(db, s) {
			return nil, core.Denied
		}
		out = append(out, growthItem{Kind: "skill", ID: s.ID, Name: s.Name, Body: s.Prompt})
	}
	return out, nil
}

func recordGrowth(tx *gorm.DB, d AgentRun) error {
	if d.GrowthRefs == "" {
		return nil
	}
	var refs growthContext
	if json.Unmarshal([]byte(d.GrowthRefs), &refs) != nil {
		return core.Denied
	}
	slices.SortFunc(refs.Notes, func(a, b reference) int { return int(a.ID - b.ID) })
	for _, v := range refs.Notes {
		r := tx.Model(&sharedNote{}).Where("id=? AND revision=?", v.ID, v.Revision).UpdateColumn("recalls", gorm.Expr("recalls+1"))
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return core.Conflict
		}
	}
	if ref := refs.Skill; ref != nil {
		r := tx.Model(&personalSkill{}).Where("id=? AND owner_id=? AND revision=? AND state='active'", ref.ID, d.UserID, ref.Revision).UpdateColumn("uses", gorm.Expr("uses+1"))
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return core.Conflict
		}
	}
	return nil
}
