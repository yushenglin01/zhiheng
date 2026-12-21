package extensions

import (
	"strings"
	"testing"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/sdk/plugin"
)

func TestSandboxRejectsNonTextAndAmbiguousNames(t *testing.T) {
	c := config.Extension{ReadFiles: true, WriteFiles: true}
	one := func(path, contents string) obj { return obj{"path": path, "content": contents} }
	for _, path := range []string{"", "/workspace/report.txt", ".", "..", "../secrets", "a/../x", "C:\\projects\\d", "~/.cache", "a/b/", "a//b", "bucket%2fsecret", ".hidden", "foo.yaml ", "a.go.", "test/\u202Etxt", "list\u0000", "a/b/c/d/e/f/g"} {
		if _, e := ParseOptions(c, obj{"files": []any{one(path, "test")}}); e == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	valid := one("示例/a b.md", "第一行\n第二行\n三")
	for _, args := range []obj{{"files": []any{valid, valid}}, {"Files": []any{valid}}, {"files": []any{one("demo.md", "abc\000")}}, {"files": []any{one("a", strings.Repeat("a", 12289))}}, {"env": obj{"file": "deny"}}, {"writable": nil}, {"files": []any{obj{"PATH": "a", "CONTENT": "b"}}}} {
		if _, e := ParseOptions(c, args); e == nil {
			t.Fatalf("accepted malformed arguments")
		}
	}
	args := obj{"files": []any{valid}, "writable": true}
	for _, perm := range []config.Extension{{}, {ReadFiles: true}, {WriteFiles: true}} {
		if _, e := ParseOptions(perm, args); e != core.Denied {
			t.Fatal("operator policy bypass")
		}
	}
	p, err := ParseOptions(c, args)
	if err != nil {
		t.Fatal(err)
	}
	w := newWorkspace(p, c)
	if v, ok := w.get("示例/a b.md", 2, 1); !ok || v != "第二行\n" {
		t.Fatal(v)
	}
	if !w.save("示例/a b.md", "modified") || !w.save("另一个.md", "x") || w.save("new", strings.Repeat("x", 64<<10)) || w.save("bad", "ab\000") {
		t.Fatal("file quota or text")
	}
	if w.input["示例/a b.md"] == "modified" || len(w.output()) != 2 {
		t.Fatal("source changed")
	}
	if _, ok := newWorkspace(Options{}, c).get("示例/a b.md", 0, 0); ok {
		t.Fatal("sandbox shared")
	}
	if newWorkspace(Options{Files: []plugin.File{{Path: "a", Content: "1"}}}, c).save("a", "overwritten") {
		t.Fatal("read-only")
	}
}
func FuzzVirtualPath(f *testing.F) {
	for _, seed := range []string{"main.go", "app/test.txt", "../project", "a::b", "folder/../ex", "folder/.meta"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, path string) {
		if validPath(path) && (strings.ContainsAny(path, "\\:\x00") || strings.HasPrefix(path, "/") || strings.Contains("/"+path, "/.") || len(path) > 200) {
			t.Fatal("not confined")
		}
	})
}
