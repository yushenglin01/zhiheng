package localindex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestControlledFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "test")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	for p, v := range map[string]string{"test/a.md": "材料", "test/b.txt": "\x00", "else": "never", "test/.hidden": "skip"} {
		if e := os.WriteFile(filepath.Join(root, p), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.Symlink("../else", filepath.Join(dir, "c.txt")); e != nil {
		t.Fatal(e)
	}
	files, e := ReadFolder(root, "test")
	if e != nil || len(files) != 3 || files["a.md"].Body != "材料" || files["c.txt"].Issue == "" || files["b.txt"].Issue == "" {
		t.Fatal(e, files)
	}
	if _, e := ReadFolder(root, ".."); e == nil {
		t.Fatal("invalid root")
	}
	if e := os.Rename(filepath.Join(dir, "a.md"), filepath.Join(dir, "d.md")); e != nil {
		t.Fatal(e)
	}
	second, e := ReadFolder(root, "test")
	if e != nil || second["d.md"].Digest != files["a.md"].Digest || second["a.md"].Path != "" {
		t.Fatal(e)
	}
}
