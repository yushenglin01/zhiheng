package server

import (
	"fmt"
	"gorm.io/gorm"
	"slices"
	"time"
	"zhiheng/internal/access"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
)

func (a *App) exportFlow(r *request) (any, error) {
	format := r.Query("format")
	if !slices.Contains([]string{"docx", "xlsx", "pptx", "pdf"}, format) || r.Query("review") != "" {
		return nil, core.Bad("请选择 Word、Excel、PowerPoint 或 PDF")
	}
	if !a.limiter.Take("flow-export:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Fail(429, "导出过于频繁，请稍后再试")
	}
	return a.readFlow(r, format)
}

// actor has already been narrowed to roles covering this specific flow action,
// employee, and skill. Never let an unrelated export role donate extra rows.
func exportIdentity(db *gorm.DB, actor core.Actor, d AgentRun, answer aiAnswer) (core.Actor, error) {
	return authorizedExport(db, actor, d, answer, "ai:flow:export")
}
func authorizedExport(db *gorm.DB, actor core.Actor, d AgentRun, answer aiAnswer, code string) (core.Actor, error) {
	grants := []core.Grant{}
	for _, g := range actor.Access.Grants {
		if g.Has(code) && (d.Kind != "data" || g.Has("bi:query:export")) {
			grants = append(grants, g)
		}
	}
	if len(grants) == 0 {
		return actor, core.Fail(403, "该任务缺少同一角色下的报告或指标导出权限")
	}
	scoped := actor
	var err error
	scoped.Access, err = access.Compile(grants, actor.Access.Limits)
	if err != nil {
		return actor, err
	}
	if d.Kind == "data" {
		if d.SourceID == nil || answer.Result == nil || answer.Result.Plan.Source != *d.SourceID {
			return actor, core.Conflict
		}
		scoped.Action = "bi:query:export"
		v, err := loadActive(db, *d.SourceID, actor)
		if err != nil {
			return actor, err
		}
		original, err := v.raw.Bind(actor, answer.Result.Plan, "")
		if err != nil {
			return actor, err
		}
		export, err := v.raw.Bind(scoped, answer.Result.Plan, "")
		if err != nil {
			return actor, err
		}
		if !equalScope(original.Filter, export.Filter) {
			return actor, core.Fail(403, "导出范围小于报告查询范围，无法下载该报告")
		}
	}
	return scoped, nil
}

func equalScope(a, b *core.RowFilter) bool {
	if a == nil || b == nil || a.All != b.All || !slices.Equal(a.Fields, b.Fields) {
		return false
	}
	if a.All {
		return true
	}
	if a.Self != b.Self || len(a.Depts) != len(b.Depts) {
		return false
	}
	for _, dept := range a.Depts {
		if !slices.Contains(b.Depts, dept) {
			return false
		}
	}
	return true
}

func reportSection(name string, d AgentRun, out aiAnswer) office.Section {
	section := office.Section{Title: name, Context: d.AgentName + "　·　" + d.SkillName, Question: d.Question, Result: out.Result}
	if out.Result == nil && out.Text != "" {
		section.Notes = append(section.Notes, out.Text)
	}
	if out.Evidence != nil {
		for i, h := range out.Evidence.Items {
			version := ""
			if h.Revision > 0 {
				version = fmt.Sprintf(" v%d", h.Revision)
			}
			section.Notes = append(section.Notes, fmt.Sprintf("[%d] %s　·　%s%s\n%s", i+1, h.Title, h.Source, version, h.Content))
		}
		if out.Evidence.Warning != "" {
			section.Notes = append(section.Notes, out.Evidence.Warning)
		}
	}
	return section
}

func (a *App) writeFlowReport(r *request, x flowRun, format string, sections []office.Section, jobs map[string]AgentRun, answers map[string]aiAnswer) (any, error) {
	when := x.CreatedAt
	if x.EndedAt != nil {
		when = *x.EndedAt
	}
	doc := office.Report{Title: x.Title, Context: fmt.Sprintf("工作流 v%d　·　运行 #%d　·　%s　·　%s（北京时间）", x.Version, x.ID, r.Actor.Name, when.In(config.Shanghai).Format("2006-01-02 15:04")), Sections: sections}
	body, e := doc.Build(format)
	if e != nil {
		return nil, e
	}
	// A slow remote citation check or file generation may overlap a revocation.
	// Verify the local document versions again, with the narrowed export grants.
	c, e := flowContextFor(r.DB, x, false)
	if e != nil {
		return nil, e
	}
	if e := a.checkTasks(r.DB, c, jobs); e != nil {
		return nil, e
	}
	for key, out := range answers {
		if out.Evidence == nil {
			continue
		}
		d := jobs[key]
		_, who, e := a.authorizeRun(r.DB, c.User, d)
		if e != nil {
			return nil, e
		}
		who, e = exportIdentity(r.DB, who, d, out)
		if e != nil {
			return nil, e
		}
		for _, h := range out.Evidence.Items {
			if h.Source != "WeKnora" {
				if e := verifyLocalHit(r.DB, who, h); e != nil {
					return nil, e
				}
			}
		}
	}
	if e := store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	if e := r.Audit(r.DB, "ai.flow.export", fmt.Sprintf("%d %s", x.ID, format)); e != nil {
		return nil, e
	}
	mime := office.WordType
	if format == "pdf" {
		mime = "application/pdf"
	}
	if format == "pptx" {
		mime = office.PowerPointType
	}
	if format == "xlsx" {
		mime = office.ExcelType
	}
	r.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="zhiheng-report-%d.%s"`, x.ID, format))
	r.Header("Cache-Control", "no-store")
	r.Data(200, mime, body)
	return nil, nil
}
