package server

import (
	"encoding/json"
	"fmt"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
)

// Export takes only a run identifier. No client-supplied file contents, URLs,
// output paths, citations, or query parameters are accepted as source material.
func (a *App) exportAnswer(r *request) (any, error) {
	format := r.Query("format")
	mime := map[string]string{"pdf": "application/pdf", "docx": office.WordType, "xlsx": office.ExcelType, "pptx": office.PowerPointType}[format]
	if mime == "" {
		return nil, core.Bad("不支持的导出格式")
	}
	if r.Token != nil || !a.limiter.Take("answer-export:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Denied
	}
	var d AgentRun
	visible := func() error {
		return r.DB.Where(`user_id=? AND user_revision=? AND state='succeeded' AND NOT hidden AND kind IN ('data','knowledge','chat')
 AND flow_run_id IS NULL AND board_id IS NULL AND thread_id IS NOT NULL AND EXISTS(SELECT 1 FROM ai_threads t WHERE t.id=ai_runs.thread_id AND t.owner_id=ai_runs.user_id AND t.state<>'trash')`, r.Actor.ID, r.Actor.Revision).First(&d, r.ID()).Error
	}
	if e := visible(); e != nil {
		return nil, e
	}
	var out aiAnswer
	if json.Unmarshal([]byte(d.Output), &out) != nil {
		return nil, core.Conflict
	}
	verify := func() error {
		_, actor, e := a.authorizeRun(r.DB, r.Actor, d)
		if e != nil {
			return e
		}
		scoped, e := authorizedExport(r.DB, actor, d, out, "ai:agent:export")
		if e != nil {
			return e
		}
		return a.verifyAnswer(r.Ctx(), r.DB, scoped, d, out)
	}
	if e := verify(); e != nil {
		return nil, e
	}
	section := reportSection("回答与依据", d, out)
	if out.Result != nil && out.Text != "" {
		section.Notes = append([]string{out.Text}, section.Notes...)
	}
	doc := office.Report{Title: "知衡 · 对话记录", Context: fmt.Sprintf("运行 #%d　·　%s　·　%s（北京时间）", d.ID, r.Actor.Name, d.CreatedAt.In(config.Shanghai).Format("2006-01-02 15:04")), Sections: []office.Section{section}}
	data, e := doc.Build(format)
	if e != nil {
		return nil, e
	}
	if e = visible(); e != nil {
		return nil, e
	}
	if e = verify(); e != nil {
		return nil, e
	}
	if e = store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "ai.run.export", fmt.Sprintf("#%d %s", d.ID, format)); e != nil {
		return nil, e
	}
	r.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="zhiheng-answer-%d.%s"`, d.ID, format))
	r.Header("Cache-Control", "no-store")
	r.Data(200, mime, data)
	return nil, nil
}
