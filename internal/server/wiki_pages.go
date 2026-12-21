package server

import (
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/core"
	"zhiheng/internal/wiki"
)

// Changes propagate through links. A cycle is visited only once.
func (b wikiBook) flagLinks(tx *gorm.DB, title string) error {
	rows, e := b.pages(tx)
	if e != nil {
		return e
	}
	ids := []int64{}
	seen := map[string]bool{title: true}
	for more := true; more; {
		more = false
		for _, v := range rows {
			if seen[v.Title] || v.Archived {
				continue
			}
			if slices.ContainsFunc(wiki.Links(v.Body), func(k string) bool { return seen[k] }) {
				seen[v.Title] = true
				more = true
			}
		}
	}
	for _, v := range rows {
		if seen[v.Title] && v.Title != title && !v.Archived && !v.NeedsReview {
			ids = append(ids, v.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return tx.Model(&wikiArticle{}).Where("id IN ?", ids).Updates(obj{"needs_review": true, "revision": gorm.Expr("revision+1")}).Error
}
func (b wikiBook) repairLinks(tx *gorm.DB, replacements map[string]string, shared bool) (int, error) {
	rows, e := b.pages(tx)
	if e != nil {
		return 0, e
	}
	count := 0
	for _, v := range rows {
		if !shared && !v.PrivatePage {
			continue
		}
		body := wiki.Repair(v.Body, replacements)
		if v.Body == body {
			continue
		}
		if utf8.RuneCountInString(body) > 8000 {
			return 0, core.Bad("修链后正文超过 8000 字，请先缩短目标名称")
		}
		v.Body = body
		v.Revision++
		v.Edited = true
		if e = tx.Save(&v).Error; e != nil {
			return 0, e
		}
		count++
	}
	return count, nil
}

type pageOperation struct {
	Revision int64             `json:"revision"`
	Action   string            `json:"action"`
	ID       int64             `json:"id"`
	Version  int64             `json:"version"`
	Title    string            `json:"title"`
	Body     string            `json:"body"`
	Changes  map[string]string `json:"changes"`
}

func validPageName(s string) bool { return core.Text(s, 80) && !strings.ContainsAny(s, "[]") }
func (a *App) maintainPages(r *request) (any, error) {
	var in pageOperation
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	var result obj
	e := r.manage(func(tx *gorm.DB) error {
		var b wikiBook
		if e := b.get(tx, r, in.Revision); e != nil {
			return e
		}
		if _, e := b.labAccess(tx, r.Actor, false); e != nil {
			return e
		}
		rows, e := b.pages(tx)
		if e != nil {
			return e
		}
		hasShared := r.Actor.Can("ai:library:collaborate")
		if !hasShared {
			rows = slices.DeleteFunc(rows, func(v wikiArticle) bool { return !v.PrivatePage })
		}
		titles := func(s string) bool {
			return slices.ContainsFunc(rows, func(v wikiArticle) bool { return !v.Archived && v.Title == s })
		}
		result = obj{"revision": b.Revision + 1}
		switch in.Action {
		case "dismiss":
			if e = tx.Model(&wikiArticle{}).Where("book_id=? AND materials_hash<>? AND needs_review", b.ID, b.materialsKey()).Updates(obj{"needs_review": false, "archived": true}).Error; e != nil {
				return e
			}
		case "repair":
			if len(in.Changes) < 1 || len(in.Changes) > 80 {
				return core.Bad("每批可修复 1 到 80 个失效链接")
			}
			for k, dest := range in.Changes {
				if !validPageName(k) || !validPageName(dest) || titles(k) || !titles(dest) {
					return core.Bad("请将失效链接指向当前可用的页面")
				}
				if slices.ContainsFunc(rows, func(v wikiArticle) bool { return !v.PrivatePage && slices.Contains(wiki.Links(v.Body), k) }) && !slices.ContainsFunc(rows, func(v wikiArticle) bool { return !v.PrivatePage && v.Title == dest && !v.Archived }) {
					return core.Bad("共建页面不能链接到私有页面")
				}
			}
			n, e := b.repairLinks(tx, in.Changes, hasShared)
			if e != nil {
				return e
			}
			result["repaired"] = n
		default:
			pos := slices.IndexFunc(rows, func(v wikiArticle) bool { return v.ID == in.ID && v.Revision == in.Version })
			if pos < 0 {
				return core.Conflict
			}
			v := rows[pos]
			old := v.Title
			if v.Archived != (in.Action == "restore") {
				return core.Conflict
			}
			switch in.Action {
			case "restore":
				v.Archived = false
				v.NeedsReview = true
			case "archive":
				v.Archived = true
			case "review":
				v.NeedsReview = false
				v.Edited = true
			case "edit", "rename":
				if !validPageName(in.Title) || in.Title != old && titles(in.Title) {
					return core.Bad("名称不合法或已被使用")
				}
				if in.Title != old && slices.ContainsFunc(rows, func(p wikiArticle) bool { return !p.Archived && p.ID != v.ID && p.Title == old }) {
					return core.Bad("请先合并同名页面或归档多余页面")
				}
				if in.Action == "edit" {
					if strings.TrimSpace(in.Body) == "" || strings.ContainsRune(in.Body, 0) || utf8.RuneCountInString(in.Body) > 8000 {
						return core.Bad("正文应为 1 到 8000 字")
					}
					v.Body = in.Body
					v.Evidence = nil
				}
				v.Title = in.Title
				v.Edited = true
				v.NeedsReview = false
			case "merge":
				count := 0
				for _, p := range rows {
					if p.ID == v.ID || p.Archived || p.Title != old || p.PrivatePage != v.PrivatePage || p.Category != v.Category {
						continue
					}
					if p.Body != v.Body {
						v.Body += "\n\n" + p.Body
					}
					if utf8.RuneCountInString(v.Body) > 8000 {
						return core.Bad("合并后超过 8000 字，请先精简正文")
					}
					p.Archived = true
					p.Revision++
					if e = tx.Save(&p).Error; e != nil {
						return e
					}
					count++
				}
				if count == 0 {
					return core.Bad("没有可合并的同类别、同权限、同标题页面")
				}
				v.Edited = true
				v.NeedsReview = true
				v.Evidence = nil
				result["merged"] = count
			default:
				return core.Bad("未知操作")
			}
			if in.Action != "review" {
				if e = b.flagLinks(tx, old); e != nil {
					return e
				}
			}
			v.Revision++
			v.AuthorID = r.Actor.ID
			v.AuthorName = r.Actor.Name
			if e = tx.Save(&v).Error; e != nil {
				return e
			}
			if v.Title != old {
				n, e := b.repairLinks(tx, map[string]string{old: v.Title}, !v.PrivatePage && hasShared)
				if e != nil {
					return e
				}
				result["repaired"] = n
			}
		}
		if e = b.save(tx, "page-"+in.Action, "", ""); e != nil {
			return e
		}
		return r.Audit(tx, "wiki.studio."+in.Action, fmt.Sprintf("#%d · 页面 #%d", b.ID, in.ID))
	})
	return result, e
}
