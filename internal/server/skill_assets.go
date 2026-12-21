package server

import (
	"bytes"
	"fmt"
	"gorm.io/gorm"
	"path"
	"slices"
	"strings"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
	"zhiheng/internal/office"
)

type skillAsset struct {
	Ref    string `json:"ref,omitempty"`
	Digest string `json:"digest,omitempty"`
	Size   int    `json:"size,omitempty"`
	MIME   string `json:"mime,omitempty"`
	Data   []byte `json:"data,omitempty"`
}
type skillBlob struct {
	Ref     string `gorm:"primaryKey"`
	Digest  string
	Content []byte
}

func (skillBlob) TableName() string { return "ai_skill_assets" }
func skillAssetPath(s string) bool {
	return validSkillPath(s) && strings.HasPrefix(s, "references/") && slices.Contains([]string{".pdf", ".png", ".jpg", ".jpeg", ".docx", ".xlsx", ".pptx"}, strings.ToLower(path.Ext(s)))
}
func validSkillPath(s string) bool {
	if !core.Text(s, 180) || strings.Count(s, "/") > 8 || strings.ContainsAny(s, "\\:") || s != path.Clean(s) || strings.HasPrefix(s, "/") || strings.Contains(s, "..") {
		return false
	}
	for _, v := range strings.Split(s, "/") {
		if strings.HasPrefix(v, ".") || strings.HasSuffix(v, ".") || strings.TrimSpace(v) != v || v == "" {
			return false
		}
	}
	return true
}
func assetDetails(name string, body []byte) (skillAsset, error) {
	if !skillAssetPath(name) || len(body) < 1 || len(body) > 3<<20 {
		return skillAsset{}, core.Bad("请在参考资料目录选择 PDF、Office 或图片，单件不超过 3 MiB")
	}
	info, e := office.Inspect(path.Base(name), body)
	if e != nil {
		return skillAsset{}, e
	}
	if info.MIME == "application/pdf" {
		for _, k := range [][]byte{[]byte("/JavaScript"), []byte("/JS"), []byte("/OpenAction"), []byte("/Launch"), []byte("/EmbeddedFile"), []byte("/Encrypt")} {
			if bytes.Contains(body, k) {
				return skillAsset{}, core.Bad("请移除加密、主动内容和嵌入文件")
			}
		}
	}
	return skillAsset{Digest: extensions.Digest(body), Size: len(body), MIME: info.MIME, Data: body}, nil
}
func (v skillAsset) read(tx *gorm.DB, name string) (skillAsset, error) {
	var blob skillBlob
	if len(v.Ref) != 40 || len(v.Data) > 0 || tx.Where("ref=? AND digest=?", v.Ref, v.Digest).Take(&blob).Error != nil {
		return skillAsset{}, core.Bad("参考资料不可用，请重新上传")
	}
	val, e := assetDetails(name, blob.Content)
	if e != nil || val.Digest != v.Digest || val.Size != v.Size || val.MIME != v.MIME {
		return skillAsset{}, core.Bad("资料标识或内容不一致")
	}
	val.Ref = v.Ref
	return val, nil
}

// Persist payloads once. Versions and market entries retain only immutable
// references. Binary documents are never concatenated into chat prompts.
func (b *skillBundle) bind(tx *gorm.DB) error {
	if e := b.valid(); e != nil {
		return e
	}
	for name, v := range b.Assets {
		if v.Ref != "" {
			if _, e := v.read(tx, name); e != nil {
				return e
			}
			continue
		}
		item, e := assetDetails(name, v.Data)
		if e != nil {
			return e
		}
		var blob skillBlob
		if e = tx.Select("ref").Where("digest=?", item.Digest).Limit(1).Find(&blob).Error; e != nil {
			return e
		}
		if blob.Ref == "" {
			blob = skillBlob{Ref: config.Random(20), Digest: item.Digest, Content: item.Data}
			if e = tx.Create(&blob).Error; e != nil {
				return e
			}
		}
		item.Ref = blob.Ref
		item.Data = nil
		b.Assets[name] = item
	}
	return nil
}
func (a *App) assetDownload(r *request) (any, error) {
	ref := r.Param("ref")
	name := r.Query("path")
	if !skillAssetPath(name) || len(ref) != 40 {
		return nil, core.Missing
	}
	var n int64
	if e := r.DB.Raw(`SELECT count(*) FROM ai_skill_versions WHERE bundle->'assets'->?->>'ref'=?`, name, ref).Scan(&n).Error; e != nil {
		return nil, e
	}
	if n == 0 {
		return nil, core.Missing
	}
	var b skillBlob
	if e := r.DB.Where("ref=?", ref).Take(&b).Error; e != nil {
		return nil, e
	}
	if extensions.Digest(b.Content) != b.Digest {
		return nil, core.Conflict
	}
	if e := r.Audit(r.DB, "skill.attachment.download", fmt.Sprintf("%s · %d B", b.Digest[:12], len(b.Content))); e != nil {
		return nil, e
	}
	return obj{"data": b.Content}, nil
}
