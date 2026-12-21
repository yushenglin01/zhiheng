package extensions

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/sdk/plugin"
)

type Options struct {
	Files    []plugin.File `json:"files,omitempty"`
	Writable bool          `json:"writable,omitempty"`
}

var relativePart = regexp.MustCompile(`^[\p{L}\p{N}_-][\p{L}\p{N}._ -]{0,79}$`)

func validPath(path string) bool {
	if !fs.ValidPath(path) || len(path) > 200 || strings.Count(path, "/") > 5 {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if !relativePart.MatchString(part) || strings.TrimRight(part, ". ") != part {
			return false
		}
	}
	return true
}
func textOnly(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool {
		return r < 32 && r != '\t' && r != '\n' && r != '\r' || r == 127 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
	}) == -1
}
func ParseOptions(c config.Extension, args map[string]any) (Options, error) {
	var p Options
	if len(args) == 0 {
		return p, nil
	}
	fail := core.Bad("请检查文件名和文本内容。最多 6 份文件，输入内容合计不超过 12 KiB")
	raw, e := json.Marshal(args)
	if e != nil || len(raw) > 16384 {
		return p, fail
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || len(p.Files) > 6 {
		return p, fail
	}
	if len(p.Files) > 0 && !c.ReadFiles || p.Writable && !c.WriteFiles {
		return p, core.Denied
	}
	// Exact JSON keys avoid case-insensitive aliases and misleading review text.
	for k := range args {
		if k != "writable" && k != "files" || args[k] == nil {
			return p, fail
		}
	}
	if len(p.Files) > 0 {
		fields, ok := args["files"].([]any)
		if !ok {
			return p, fail
		}
		for _, v := range fields {
			row, ok := v.(map[string]any)
			if !ok || len(row) != 2 || row["path"] == nil || row["content"] == nil {
				return p, fail
			}
		}
	}
	n := 0
	seen := map[string]bool{}
	for _, f := range p.Files {
		n += len(f.Content)
		if !validPath(f.Path) || seen[f.Path] || n > 12<<10 || !textOnly(f.Content) {
			return p, fail
		}
		seen[f.Path] = true
	}
	return p, nil
}

// Each run has an in-memory file namespace. No user-controlled path is ever
// passed to the OS. Input files are immutable, edits are separate outputs.
type workspace struct {
	input       map[string]string
	edits       map[string]string
	read, write bool
}

func newWorkspace(p Options, c config.Extension) *workspace {
	w := &workspace{map[string]string{}, map[string]string{}, c.ReadFiles, p.Writable && c.WriteFiles}
	for _, v := range p.Files {
		w.input[v.Path] = v.Content
	}
	return w
}
func (w *workspace) save(path, body string) bool {
	if !w.write || !validPath(path) || !textOnly(body) {
		return false
	}
	n := len(body)
	for k, v := range w.edits {
		if k != path {
			n += len(v)
		}
	}
	if n > 64<<10 {
		return false
	}
	if _, ok := w.edits[path]; !ok && len(w.edits) >= 10 {
		return false
	}
	w.edits[path] = body
	return true
}
func (w *workspace) get(path string, line, limit int) (string, bool) {
	if !w.read || !validPath(path) || line < 0 || limit < 0 {
		return "", false
	}
	content, ok := w.edits[path]
	if !ok {
		content, ok = w.input[path]
	}
	if !ok {
		return "", false
	}
	if line < 2 && limit == 0 {
		return content, true
	}
	rows := strings.SplitAfter(content, "\n")
	from := max(line-1, 0)
	if from >= len(rows) {
		return "", true
	}
	rows = rows[from:]
	if limit > 0 && limit < len(rows) {
		rows = rows[:limit]
	}
	return strings.Join(rows, ""), true
}
func (w *workspace) output() []plugin.File {
	keys := []string{}
	for k := range w.edits {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	files := []plugin.File{}
	for _, k := range keys {
		files = append(files, plugin.File{Path: k, Content: w.edits[k]})
	}
	return files
}
