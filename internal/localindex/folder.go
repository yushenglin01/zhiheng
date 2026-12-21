package localindex

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/office"
)

const LibraryRoot = "/mnt/zhiheng/library"

type Input struct{ Path, Digest, Body, Issue string }

var ErrRead = errors.New("controlled folder unavailable or exceeds scan limit")

func ReadFolder(parent, alias string) (map[string]Input, error) {
	if !fs.ValidPath(alias) || strings.Contains(alias, "/") || alias == "." {
		return nil, ErrRead
	}
	base, e := os.OpenRoot(parent)
	if e != nil {
		return nil, ErrRead
	}
	defer base.Close()
	info, e := base.Lstat(alias)
	if e != nil || !info.IsDir() {
		return nil, ErrRead
	}
	root, e := base.OpenRoot(alias)
	if e != nil {
		return nil, ErrRead
	}
	defer root.Close()
	out := map[string]Input{}
	total, count := 0, 0
	e = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, e error) error {
		if e != nil {
			return ErrRead
		}
		if name == "." {
			return nil
		}
		count++
		if count > 1500 || len(name) > 400 || !utf8.ValidString(name) || strings.ContainsAny(name, "\x00\r\n") {
			return ErrRead
		}
		if strings.HasPrefix(entry.Name(), ".") || strings.Count(name, "/") > 6 {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if len(out) >= 500 {
			return ErrRead
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			out[name] = Input{Path: name, Issue: "忽略符号链接和非普通文件"}
			return nil
		}
		item, n := readOne(root, name)
		total += n
		if total > 32<<20 {
			return ErrRead
		}
		out[name] = item
		return nil
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}
func readOne(root *os.Root, name string) (Input, int) {
	item := Input{Path: name}
	fail := func(reason string) (Input, int) { item.Issue = reason; item.Body = ""; return item, 0 }
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".txt", ".md", ".csv", ".docx":
	default:
		return fail("请使用 TXT、Markdown、CSV 或 DOCX，扫描件请用批量上传")
	}
	info, e := root.Lstat(name)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > office.MaxUpload {
		return fail("文件为空、不可读取或超过 3 MiB")
	}
	f, e := root.Open(name)
	if e != nil {
		return fail("读取受限，请核对只读挂载权限")
	}
	defer f.Close()
	actual, e := f.Stat()
	if e != nil || !actual.Mode().IsRegular() || !os.SameFile(actual, info) {
		return fail("文件正在变更，请重试")
	}
	raw, e := io.ReadAll(io.LimitReader(f, office.MaxUpload+1))
	after, statErr := f.Stat()
	if e != nil || statErr != nil || int64(len(raw)) != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return fail("文件正在变更，请重试")
	}
	item.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	text := strings.TrimPrefix(string(raw), "\ufeff")
	if ext == ".docx" {
		text, e = office.ReadDOCX(raw)
		if e != nil {
			item.Issue = "无法读取 Word 正文，请核对格式"
			return item, len(raw)
		}
	}
	text = strings.TrimSpace(text)
	if !utf8.ValidString(text) || text == "" || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > 50000 {
		item.Issue = "正文须为非空 UTF-8 文本且不超过 5 万字"
	} else {
		item.Body = text
	}
	return item, len(raw)
}
