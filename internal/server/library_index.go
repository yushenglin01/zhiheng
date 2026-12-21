package server

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/localindex"
	"zhiheng/internal/store"
)

type evidencePage struct {
	DocumentID int64  `json:"documentId"`
	Revision   int64  `json:"revision"`
	Page       int    `json:"page"`
	Body       string `json:"body"`
	MIME       string `json:"mime,omitempty" gorm:"column:mime"`
	Raster     []byte `json:"raster,omitempty"`
	Source     string `json:"source,omitempty"`
}

func (evidencePage) TableName() string { return "knowledge_pages" }

type indexedChunk struct {
	ID                   int64
	DocumentID, Revision int64
	Page, Paragraph      int
	Body, Terms          string
	Embedding            localindex.Vector `gorm:"serializer:json;type:jsonb"`
}

func (indexedChunk) TableName() string { return "knowledge_chunks" }

type glossary struct {
	ID        int64      `json:"id"`
	Groups    [][]string `gorm:"serializer:json;type:jsonb" json:"groups"`
	AuthorID  int64      `json:"authorId"`
	CreatedAt time.Time  `json:"createdAt"`
}

func (glossary) TableName() string { return "knowledge_lexicons" }
func vocabulary(db *gorm.DB) (glossary, error) {
	var lex glossary
	e := db.Order("id DESC").Limit(1).Find(&lex).Error
	if lex.ID == 0 {
		lex.Groups = [][]string{{"投放消耗", "投放花费", "广告支出"}, {"新增用户", "新客人数"}, {"差旅报销", "出差报账"}}
	}
	return lex, e
}
func (a *App) glossaryRead(r *request) (any, error) { return vocabulary(r.DB) }
func (a *App) glossarySave(r *request) (any, error) {
	var p struct {
		ID     int64      `json:"id"`
		Groups [][]string `json:"groups"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.Groups == nil || len(p.Groups) > 200 {
		return nil, core.Bad("每个空间最多 200 组企业同义词")
	}
	seen := map[string]bool{}
	for _, g := range p.Groups {
		if len(g) < 2 || len(g) > 8 {
			return nil, core.Bad("每组需要 2 到 8 个词条")
		}
		for _, s := range g {
			k := strings.ToLower(s)
			if !core.Text(s, 40) || seen[k] {
				return nil, core.Bad("请检查词条长度和重复内容")
			}
			seen[k] = true
		}
	}
	out := glossary{Groups: p.Groups, AuthorID: r.Actor.ID}
	e := r.manage(func(tx *gorm.DB) error {
		old, e := vocabulary(tx)
		if e != nil {
			return e
		}
		if old.ID != p.ID {
			return core.Conflict
		}
		if e := tx.Create(&out).Error; e != nil {
			return e
		}
		return r.Audit(tx, "knowledge.glossary", fmt.Sprintf("v%d · %d 组", out.ID, len(out.Groups)))
	})
	return out, e
}
func indexDocument(tx *gorm.DB, d store.Document, pages []evidencePage) error {
	if err := tx.Where("document_id=?", d.ID).Delete(&indexedChunk{}).Error; err != nil {
		return err
	}
	if err := tx.Where("document_id=?", d.ID).Delete(&evidencePage{}).Error; err != nil {
		return err
	}
	content := []string{}
	for i := range pages {
		p := &pages[i]
		p.DocumentID = d.ID
		p.Revision = d.Revision
		p.Page = i + 1
		content = append(content, p.Body)
	}
	if len(pages) > 0 {
		if e := tx.CreateInBatches(pages, 4).Error; e != nil {
			return e
		}
	} else {
		content = append(content, d.Body)
	}
	rows := []indexedChunk{}
	for _, p := range localindex.Split(content) {
		embedding := localindex.Embed(d.Title + "\n" + p.Body)
		rows = append(rows, indexedChunk{DocumentID: d.ID, Revision: d.Revision, Page: p.Page, Paragraph: p.Paragraph, Body: p.Body, Embedding: embedding, Terms: strings.Join(embedding.Terms(), " ")})
	}
	if len(rows) == 0 {
		return core.Bad("请确认正文不是空白")
	}
	return tx.CreateInBatches(rows, 48).Error
}

// Backfill only derived indices. Lock individual source revisions and never
// modify document ownership, dates, permissions or source text.
func (a *App) indexLoop(ctx context.Context) {
	for ctx.Err() == nil {
		db := a.DB.WithContext(ctx)
		n := 0
		e := db.Transaction(func(tx *gorm.DB) error {
			var docs []store.Document
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("NOT retired AND NOT EXISTS (SELECT 1 FROM knowledge_chunks c WHERE c.document_id=documents.id AND c.revision=documents.revision)").Order("id").Limit(6).Find(&docs).Error; e != nil {
				return e
			}
			n = len(docs)
			for _, d := range docs {
				var pages []evidencePage
				if err := tx.Where("document_id=? AND revision=?", d.ID, d.Revision).Order("page").Find(&pages).Error; err != nil {
					return err
				}
				if e := indexDocument(tx, d, pages); e != nil {
					return e
				}
			}
			return nil
		})
		delay := 500 * time.Millisecond
		if n < 6 || e != nil {
			delay = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
func searchLocal(db *gorm.DB, u core.Actor, focus string) ([]agent.Hit, error) {
	lex, e := vocabulary(db)
	if e != nil {
		return nil, e
	}
	query := localindex.Parse(focus, lex.Groups)
	if len(query.Variants) == 0 {
		return []agent.Hit{}, nil
	}

	// Keep the embedding projection explicit. The authorization subquery is
	// applied before ranking or limiting, including when the index is stale.
	type row struct {
		ID, DocumentID, Revision int64
		Page, Paragraph          int
		Title, Body              string
		Embedding                localindex.Vector `gorm:"serializer:json;type:jsonb"`
		Lexical                  float64
	}
	var rows []row
	ts := query.TSQuery()
	search := db.Table("knowledge_chunks AS c").Joins("JOIN documents AS d ON d.id=c.document_id AND d.revision=c.revision").Where("d.id IN (?)", visibleDocs(db, u).Select("id"))
	where := db.Session(&gorm.Session{NewDB: true}).Where("FALSE")
	if ts != "" {
		where = where.Or("c.lexemes @@ to_tsquery('simple',?)", ts)
	}
	for _, v := range query.Variants {
		where = where.Or("strpos(lower(c.body),?)>0 OR strpos(lower(d.title),?)>0", v.Text, v.Text)
	}
	search = search.Where(where).Select("c.id,c.document_id,c.revision,c.page,c.paragraph,d.title,c.body,c.embedding,ts_rank_cd(c.lexemes,to_tsquery('simple',?),32) AS lexical", ts)
	order := clause.OrderBy{Expression: clause.Expr{SQL: "(strpos(lower(c.body),lower(?))>0) DESC,(strpos(lower(d.title),lower(?))>0) DESC,lexical DESC,d.updated_at DESC,c.id", Vars: []any{focus, focus}}}
	if e := search.Clauses(order).Limit(320).Scan(&rows).Error; e != nil {
		return nil, e
	}
	type scored struct {
		hit   agent.Hit
		value float64
	}
	results := []scored{}
	for _, r := range rows {
		score, method := query.Score(r.Title, r.Body, r.Embedding, r.Lexical)
		if score <= 0 {
			continue
		}
		results = append(results, scored{agent.Hit{ID: fmt.Sprint(r.DocumentID), Title: r.Title, Revision: r.Revision, Content: r.Body, Source: "平台知识库", Page: r.Page, Paragraph: r.Paragraph, Match: method}, score})
	}
	// Documents created by older writers remain searchable during backfill.
	var docs []store.Document
	if e := visibleDocs(db, u).Where("NOT EXISTS (SELECT 1 FROM knowledge_chunks c WHERE c.document_id=documents.id AND c.revision=documents.revision)").Where("strpos(lower(title),lower(?))>0 OR strpos(lower(body),lower(?))>0", focus, focus).Order("updated_at DESC").Limit(15).Find(&docs).Error; e != nil {
		return nil, e
	}
	for _, d := range docs {
		results = append(results, scored{agent.Hit{ID: fmt.Sprint(d.ID), Title: d.Title, Revision: d.Revision, Content: agent.Passage(d.Body, focus), Source: "平台知识库", Page: 1, Paragraph: 1, Match: "exact"}, 2.1})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].value > results[j].value })
	hits := []agent.Hit{}
	seen := map[string]bool{}
	for _, v := range results {
		if seen[v.hit.ID] {
			continue
		}
		seen[v.hit.ID] = true
		hits = append(hits, v.hit)
		if len(hits) == 15 {
			break
		}
	}
	return hits, nil
}
func (a *App) sourceEvidence(r *request) (any, error) {
	pg, e := strconv.Atoi(r.Query("page"))
	rev, er := strconv.ParseInt(r.Query("revision"), 10, 64)
	if e != nil || er != nil || pg < 1 || pg > 120 || rev < 1 {
		return nil, core.Bad("需要指定资料页码和版本")
	}
	who := r.Actor.WithAction("knowledge:document:search")
	var d store.Document
	if e := visibleDocs(r.DB, who).Where("revision=?", rev).First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	var page evidencePage
	if err := r.DB.Where("document_id=? AND revision=? AND page=?", d.ID, d.Revision, pg).Limit(1).Find(&page).Error; err != nil {
		return nil, err
	}
	if page.DocumentID == 0 {
		var n int64
		if err := r.DB.Model(&evidencePage{}).Where("document_id=?", d.ID).Count(&n).Error; err != nil {
			return nil, err
		}
		if n != 0 || pg != 1 {
			return nil, core.Denied
		}
		page = evidencePage{DocumentID: d.ID, Revision: rev, Page: 1, Body: d.Body}
	}
	if e := verifyLocalHit(r.DB, who, agent.Hit{ID: fmt.Sprint(d.ID), Revision: d.Revision}); e != nil {
		return nil, e
	}
	return page, store.Fresh(r.DB, who)
}
