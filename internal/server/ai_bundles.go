package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
)

type skillBundle struct {
	Assets map[string]skillAsset `json:"assets,omitempty"`
	Files  map[string]string     `json:"files,omitempty"`
	Module []byte                `json:"module,omitempty"`
}

func (b skillBundle) valid() error {
	if len(b.Files)+len(b.Assets) > 48 || len(b.Module) > 96<<10 {
		return core.Bad("最多 48 个资料文件，扩展模块上限 96 KB")
	}
	total := 0
	names := map[string]bool{}
	for k, v := range b.Files {
		name := strings.ToLower(k)
		total += len(v)
		if !core.Text(k, 180) || !utf8.ValidString(v) || strings.ContainsRune(v, 0) || len(v) > 16<<10 || total > 192<<10 || names[name] || !safeSkillPath(k) {
			return core.Bad("请检查说明、模板、参考资料和 scripts 下的 Python / Shell 脚本，单件 16 KB，合计 192 KB")
		}
		names[name] = true
	}
	binarySize := 0
	for k, v := range b.Assets {
		name := strings.ToLower(k)
		if names[name] || !skillAssetPath(k) {
			return core.Bad("请检查参考资料路径或同名文件")
		}
		names[name] = true
		if v.Ref != "" {
			if len(v.Ref) != 40 || len(v.Digest) != 64 || v.Size <= 0 || v.Size > 3<<20 || len(v.Data) > 0 || !core.Text(v.MIME, 100) {
				return core.Bad("无效的参考资料标识")
			}
			binarySize += v.Size
		} else {
			if _, e := assetDetails(k, v.Data); e != nil {
				return e
			}
			binarySize += len(v.Data)
		}
		if binarySize > 6<<20 {
			return core.Bad("技能二进制附件总量最多 6 MiB")
		}
	}
	return nil
}

var scriptPath = regexp.MustCompile(`^scripts/[a-zA-Z0-9_][a-zA-Z0-9_./-]{0,130}\.(py|sh)$`)

func scriptFile(p string) bool { return config.LabPath(p) && scriptPath.MatchString(p) }
func safeSkillPath(p string) bool {
	if scriptFile(p) {
		return true
	}
	if !validSkillPath(p) {
		return false
	}
	if slices.Contains([]string{"LICENSE", "LICENSE.md", "README.md", "LESSONS.md"}, p) {
		return true
	}
	if !strings.HasPrefix(p, "references/") && !strings.HasPrefix(p, "templates/") {
		return false
	}
	return slices.Contains([]string{".md", ".txt", ".json"}, strings.ToLower(path.Ext(p)))
}
func (b skillBundle) context() string {
	var out strings.Builder
	keys := []string{}
	for k := range b.Files {
		if k == "LESSONS.md" || strings.HasPrefix(k, "references/") || strings.HasPrefix(k, "templates/") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.WriteString("\n资料 " + k + "\n" + b.Files[k])
	}
	return string([]rune(out.String())[:min(4000, utf8.RuneCountInString(out.String()))])
}
func unpackSkill(raw []byte) (skill, error) {
	var s skill
	bad := core.Bad("请上传含 SKILL.md 的 ZIP，禁止越界路径、链接、重名、加密或超限文件")
	if len(raw) > 7<<20 {
		return s, bad
	}
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(z.File) > 120 {
		return s, bad
	}
	bundle := skillBundle{Files: map[string]string{}, Assets: map[string]skillAsset{}}
	seen := map[string]bool{}
	content := ""
	root := ""
	for _, f := range z.File {
		if path.Base(f.Name) == "SKILL.md" && strings.Count(f.Name, "/") == 1 {
			if !validSkillPath(path.Dir(f.Name)) {
				return s, bad
			}
			root = path.Dir(f.Name) + "/"
		}
	}
	budget := int64(7 << 20)
	for _, f := range z.File {
		name := strings.TrimPrefix(f.Name, root)
		if !strings.HasPrefix(f.Name, root) || f.Flags&1 != 0 || !utf8.ValidString(f.Name) || strings.ContainsAny(f.Name, "\\:") || strings.HasPrefix(f.Name, "/") || strings.Contains(f.Name, "..") || f.UncompressedSize64 > uint64(budget) {
			return s, bad
		}
		if f.FileInfo().IsDir() && (name == "" || (strings.HasPrefix(name, "references/") || strings.HasPrefix(name, "templates/") || strings.HasPrefix(name, "scripts/")) && validSkillPath(strings.TrimSuffix(name, "/"))) {
			continue
		}
		if !f.Mode().IsRegular() || seen[name] || name != "SKILL.md" && name != "transform.wasm" && !safeSkillPath(name) && !skillAssetPath(name) {
			return s, bad
		}
		seen[name] = true
		r, e := f.Open()
		if e != nil {
			return s, bad
		}
		data, e := io.ReadAll(io.LimitReader(r, budget+1))
		closeErr := r.Close()
		budget -= int64(len(data))
		if e != nil || closeErr != nil || budget < 0 || uint64(len(data)) != f.UncompressedSize64 {
			return s, bad
		}
		switch name {
		case "SKILL.md":
			content = string(data)
		case "transform.wasm":
			if len(data) == 0 {
				return s, bad
			}
			bundle.Module = data
		default:
			if skillAssetPath(name) {
				item, e := assetDetails(name, data)
				if e != nil {
					return s, e
				}
				bundle.Assets[name] = item
			} else {
				bundle.Files[name] = string(data)
			}
		}
	}
	s, e = parsePackage(content)
	if e != nil {
		return s, e
	}
	s.Bundle = bundle
	return s, bundle.valid()
}
func skillDescriptor(s skill) (string, error) {
	if s.Kind == "tool" {
		return "", core.Bad("工具绑定须在所在环境单独登记")
	}
	meta, e := yaml.Marshal(skillHeader{Name: s.Code, Title: s.Name, Description: s.Note, Kind: s.Kind, Template: s.Template})
	if e != nil {
		return "", e
	}
	return "---\n" + string(meta) + "---\n" + s.Prompt + "\n", nil
}
func packSkill(s skill) ([]byte, error) {
	desc, e := skillDescriptor(s)
	if e != nil {
		return nil, e
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	files := map[string][]byte{"SKILL.md": []byte(desc)}
	keys := []string{"SKILL.md"}
	for k, v := range s.Bundle.Files {
		keys = append(keys, k)
		files[k] = []byte(v)
	}
	for k, v := range s.Bundle.Assets {
		if len(v.Data) == 0 {
			return nil, core.Conflict
		}
		keys = append(keys, k)
		files[k] = v.Data
	}
	if len(s.Bundle.Module) > 0 {
		keys = append(keys, "transform.wasm")
		files["transform.wasm"] = s.Bundle.Module
	}
	sort.Strings(keys)
	for _, k := range keys {
		w, e := z.Create(k)
		if e != nil {
			return nil, e
		}
		if _, e = w.Write(files[k]); e != nil {
			return nil, e
		}
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}
func (a *App) checkBundle(ctx context.Context, s skill) error {
	if err := s.Bundle.valid(); err != nil {
		return err
	}
	b := s.Bundle.Module
	if len(b) == 0 {
		return nil
	}
	if s.Kind == "tool" || !slices.Contains(a.Cfg.Services.ApprovedTransforms, extensions.Digest(b)) {
		return core.Bad("扩展未登记或不能用于工具，请联系运维核对 SHA-256")
	}
	if _, e := extensions.Transform(ctx, b, extensions.Digest(b), "", true); e != nil {
		return core.Bad("扩展不符合纯文本转换接口")
	}
	return nil
}
func (a *App) bundlePreview(r *request) (any, error) {
	var p struct {
		Archive []byte `json:"archive"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	s, e := unpackSkill(p.Archive)
	if e != nil {
		return nil, e
	}
	digest := ""
	issue := ""
	if len(s.Bundle.Module) > 0 {
		digest = extensions.Digest(s.Bundle.Module)
	}
	if e = a.checkBundle(r.Ctx(), s); e != nil {
		_, issue = core.Public(e)
	}
	return obj{"skill": s, "hash": digest, "issue": issue}, nil
}
func (a *App) bundleExport(r *request) (any, error) {
	var s skill
	if e := r.DB.First(&s, r.ID()).Error; e != nil {
		return nil, e
	}
	for k, v := range s.Bundle.Assets {
		x, e := v.read(r.DB, k)
		if e != nil {
			return nil, e
		}
		s.Bundle.Assets[k] = x
	}
	data, e := packSkill(s)
	if e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "ai.skill.archive", s.Code); e != nil {
		return nil, e
	}
	return obj{"archive": data, "hash": extensions.Digest(data)}, nil
}

type marketOffer struct {
	ID             int64      `json:"id"`
	PublisherID    int64      `json:"-"`
	SourceID       *int64     `json:"sourceId"`
	SourceRevision int64      `json:"sourceRevision"`
	Snapshot       string     `json:"-"`
	Digest         string     `json:"digest"`
	CreatedAt      time.Time  `json:"createdAt"`
	WithdrawnAt    *time.Time `json:"-"`
	Installs       int64      `json:"installs"`
}

func (marketOffer) TableName() string { return "ai_market" }
func (a *App) publishSkill(r *request) (any, error) {
	var p revisionBody
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var offer marketOffer
	err := r.manage(func(tx *gorm.DB) error {
		var s skill
		if e := tx.First(&s, r.ID()).Error; e != nil {
			return e
		}
		if s.Revision != p.Revision {
			return core.Conflict
		}
		if e := skillEditable(tx, s.ID); e != nil {
			return e
		}
		if s.Kind == "tool" || !s.Active {
			return core.Bad("仅可发布已启用的非工具技能")
		}
		if e := a.checkBundle(r.Ctx(), s); e != nil {
			return e
		}
		raw := core.JSON(s)
		offer = marketOffer{PublisherID: r.Actor.ID, SourceID: &s.ID, SourceRevision: s.Revision, Snapshot: raw, Digest: extensions.Digest([]byte(raw))}
		if e := tx.Create(&offer).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.market.publish", fmt.Sprintf("%s · v%d · %s", s.Code, s.Revision, offer.Digest))
	})
	return offer, err
}
func (a *App) market(r *request) (any, error) {
	var items []marketOffer
	if err := r.DB.Where("withdrawn_at IS NULL").Order("id DESC").Limit(300).Find(&items).Error; err != nil {
		return nil, err
	}
	out := []obj{}
	for _, it := range items {
		var s skill
		if err := json.Unmarshal([]byte(it.Snapshot), &s); err != nil {
			return nil, err
		}
		out = append(out, obj{"offer": it, "name": s.Name, "code": s.Code, "note": s.Note, "kind": s.Kind, "files": len(s.Bundle.Files) + len(s.Bundle.Assets), "extension": len(s.Bundle.Module) > 0})
	}
	return out, nil
}
func (a *App) viewOffer(r *request) (any, error) {
	var it marketOffer
	if e := r.DB.Where("withdrawn_at IS NULL").First(&it, r.ID()).Error; e != nil {
		return nil, e
	}
	var s skill
	if e := json.Unmarshal([]byte(it.Snapshot), &s); e != nil {
		return nil, e
	}
	issue := ""
	if extensions.Digest([]byte(core.JSON(s))) != it.Digest {
		return nil, core.Conflict
	}
	if e := a.checkBundle(r.Ctx(), s); e != nil {
		_, issue = core.Public(e)
	}
	return obj{"offer": it, "skill": s, "issue": issue}, nil
}
func (a *App) installSkill(r *request) (any, error) {
	var p struct {
		Code   string `json:"code"`
		Name   string `json:"name"`
		Digest string `json:"digest"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !identifier.MatchString(p.Code) || !core.Text(p.Name, 48) {
		return nil, core.Bad("请填写安装名称与新编码")
	}
	var s skill
	err := r.manage(func(tx *gorm.DB) error {
		var it marketOffer
		if e := tx.Where("withdrawn_at IS NULL").First(&it, r.ID()).Error; e != nil {
			return e
		}
		if e := json.Unmarshal([]byte(it.Snapshot), &s); e != nil {
			return e
		}
		if it.Digest != p.Digest || extensions.Digest([]byte(core.JSON(s))) != it.Digest {
			return core.Conflict
		}
		s.Definition = Definition{Code: p.Code, Name: p.Name, Note: s.Note, Revision: 1}
		if e := validateSkill(&s); e != nil {
			return e
		}
		if e := a.checkBundle(r.Ctx(), s); e != nil {
			return e
		}
		if e := tx.Create(&s).Error; e != nil {
			return e
		}
		if e := tx.Model(&it).Update("installs", gorm.Expr("installs+1")).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.market.install", s.Code+" · "+it.Digest)
	})
	return s, err
}
func (a *App) withdrawOffer(r *request) (any, error) {
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		q := tx.Model(&marketOffer{}).Where("id=? AND withdrawn_at IS NULL", r.ID()).Update("withdrawn_at", time.Now())
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return core.Missing
		}
		return r.Audit(tx, "ai.market.withdraw", fmt.Sprint(r.ID()))
	})
}
