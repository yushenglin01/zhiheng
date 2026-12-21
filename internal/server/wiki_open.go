package server

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type wikiKey struct {
	ID            int64      `json:"id"`
	BookID        int64      `json:"bookId"`
	Digest        string     `json:"-"`
	Prefix        string     `json:"prefix"`
	Name          string     `json:"name"`
	Scopes        []string   `json:"scopes" gorm:"serializer:json"`
	SourceSet     string     `json:"-"`
	Issuer        string     `json:"-"`
	OwnerRevision int64      `json:"-"`
	ExpiresAt     time.Time  `json:"expiresAt"`
	RevokedAt     *time.Time `json:"revokedAt"`
	CreatedAt     time.Time  `json:"createdAt"`
}

func (a *App) labKeys(r *request) (any, error) {
	var in struct {
		Revision int64    `json:"revision"`
		Revoke   int64    `json:"revoke"`
		Name     string   `json:"name"`
		Scopes   []string `json:"scopes"`
		Days     int      `json:"days"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if r.Token != nil {
		return nil, core.Denied
	}
	var raw string
	e := r.manage(func(tx *gorm.DB) error {
		var b wikiBook
		if e := b.get(tx, r, in.Revision); e != nil {
			return e
		}
		if in.Revoke > 0 {
			q := tx.Model(&wikiKey{}).Where("book_id=? AND id=? AND revoked_at IS NULL", b.ID, in.Revoke).Update("revoked_at", time.Now())
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected != 1 {
				return core.Missing
			}
			return r.Audit(tx, "wiki.key.revoke", fmt.Sprint(in.Revoke))
		}
		if !core.Text(in.Name, 48) || in.Days < 1 || in.Days > 90 || len(in.Scopes) < 1 || !unique(in.Scopes) {
			return core.Bad("请填写名称、授权用途和 1 到 90 天有效期")
		}
		for _, s := range in.Scopes {
			if !slices.Contains([]string{"search", "source", "graph", "changes", "research"}, s) {
				return core.Bad("未支持的用途")
			}
		}
		if _, e := b.labAccess(tx, r.Actor, false); e != nil {
			return e
		}
		if _, e := briefDocuments(tx, r.Actor.WithAction(keyPermission), b.Materials, true, false); e != nil {
			return e
		}
		var n int64
		if e := tx.Model(&wikiKey{}).Where("book_id=? AND revoked_at IS NULL AND expires_at>now()", b.ID).Count(&n).Error; e != nil {
			return e
		}
		if n >= 12 {
			return core.Bad("每个专题最多 12 个有效密钥")
		}
		raw = "zhk_" + config.Random(32)
		v := wikiKey{BookID: b.ID, Digest: tokenHash(raw), Prefix: raw[:12], Name: in.Name, Scopes: in.Scopes, SourceSet: b.sourceSet(), Issuer: r.Actor.Issuer, OwnerRevision: r.Actor.Revision, ExpiresAt: time.Now().Add(time.Duration(in.Days) * 24 * time.Hour)}
		if e := tx.Create(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "wiki.key.issue", fmt.Sprintf("#%d · 密钥 #%d", b.ID, v.ID))
	})
	return obj{"token": raw}, e
}
func (a *App) checkLibraryKey(tx *gorm.DB, b wikiBook, u core.Actor, id int64, scope string) error {
	var k wikiKey
	if !u.Can(keyPermission) || tx.Where("book_id=? AND owner_revision=? AND revoked_at IS NULL AND expires_at>now()", b.ID, u.Revision).First(&k, id).Error != nil || !slices.Contains(k.Scopes, scope) || k.SourceSet != b.sourceSet() || k.Issuer != "" && !a.identityValid(tx, u.ID, k.Issuer, k.CreatedAt) {
		return core.Denied
	}
	if _, e := briefDocuments(tx, u.WithAction(keyPermission), b.Materials, true, false); e != nil {
		return core.Denied
	}
	return b.revalidate(tx, u)
}
func (a *App) libraryOpen(r *request) (any, error) {
	if !a.limiter.Take("wiki-key-ip:"+r.ClientIP(), 240, time.Minute) {
		return nil, core.Fail(429, "接口请求过多")
	}
	h := r.Request.Header.Values("Authorization")
	if len(h) != 1 || len(h[0]) != 75 || !strings.HasPrefix(h[0], "Bearer zhk_") || r.GetHeader("Cookie") != "" {
		return nil, invalidToken
	}
	var k wikiKey
	if e := r.DB.Where("book_id=? AND digest=? AND revoked_at IS NULL AND expires_at>now()", r.ID(), tokenHash(h[0][7:])).Take(&k).Error; e != nil {
		return nil, invalidToken
	}
	if !a.limiter.Take(fmt.Sprintf("wiki-key:%d", k.ID), 90, time.Minute) {
		return nil, core.Fail(429, "密钥调用过于频繁")
	}
	var b wikiBook
	if e := r.DB.First(&b, k.BookID).Error; e != nil {
		return nil, invalidToken
	}
	u, e := flowUser(r.DB, b.OwnerID, k.OwnerRevision)
	if e != nil {
		return nil, invalidToken
	}
	r.Actor = u
	method := strings.Split(r.FullPath(), "/")[5]
	if e = a.checkLibraryKey(r.DB, b, u, k.ID, method); e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "wiki.api."+method, fmt.Sprintf("#%d · 密钥 #%d", b.ID, k.ID)); e != nil {
		return nil, e
	}
	if method == "research" {
		if r.Request.Method == "GET" {
			return a.jobFeed(r, k.ID)
		}
		var in struct {
			Question string `json:"question"`
		}
		if e = r.BindJSON(&in); e != nil {
			return nil, e
		}
		return a.queueLibrary(r, b.Revision, "research", in.Question, k.ID)
	}
	var result any
	if method == "changes" {
		after, e := strconv.ParseInt(r.DefaultQuery("after", "0"), 10, 64)
		if e != nil || after < 0 {
			return nil, core.Bad("无效游标")
		}
		rows := []wikiEntry{}
		if e = r.DB.Select("id,revision,action,created_at").Where("book_id=? AND revision>? AND revision<=?", b.ID, after, b.Revision).Order("revision").Limit(100).Find(&rows).Error; e != nil {
			return nil, e
		}
		if len(rows) > 0 {
			after = rows[len(rows)-1].Revision
		}
		result = obj{"items": rows, "after": after, "revision": b.Revision, "materials": b.Materials}
	} else {
		p, e := b.labSettings(r.DB)
		if e != nil {
			return nil, e
		}
		var c wikiCache
		if e = r.DB.Where("book_id=? AND signature=?", b.ID, b.signature(p)).Take(&c).Error; e != nil {
			return nil, core.Fail(409, "请由专题所有者重建当前版本的缓存")
		}
		switch method {
		case "search":
			q := r.Query("q")
			if !core.Text(q, 200) {
				return nil, core.Bad("请填写查询内容")
			}
			items := c.Snapshot.Search(q, 20, false)
			for i := range items {
				items[i].Hash = ""
			}
			result = obj{"items": items, "version": c.Signature}
		case "source":
			id, e := strconv.Atoi(r.Query("chunk"))
			if e != nil || id < 1 || id > len(c.Snapshot.Chunks) {
				return nil, core.Missing
			}
			if r.Query("version") != c.Signature {
				return nil, core.Conflict
			}
			item := c.Snapshot.Chunks[id-1]
			item.Hash = ""
			result = item
		case "graph":
			hops, e := strconv.Atoi(r.DefaultQuery("hops", "1"))
			if e != nil {
				return nil, core.Bad("无效跳数")
			}
			edges, e := c.Snapshot.Neighbors(r.DefaultQuery("key", "overview"), hops)
			if e != nil {
				return nil, e
			}
			result = obj{"edges": edges, "materials": b.Materials, "version": c.Signature}
		default:
			return nil, core.Missing
		}
	}
	return result, a.checkLibraryKey(r.DB, b, u, k.ID, method)
}
