package config

import (
	"maps"
	"strings"
	"testing"
)

func TestWorkspaceBrowserPolicy(t *testing.T) {
	const desk = "https://work.example/desk"
	const target = "https://store.example/submit"
	hosts := []string{"work.example", "store.example"}
	space := ActionSpace{SessionHosts: hosts[:1], UploadTargets: []string{target}}
	ext := Extension{Name: "跨站", Protocol: "browser", Hosts: hosts, Version: "2.0", Workspace: &space}
	open := map[string]any{"action": "open", "value": "https://store.example/inbox"}
	upload := map[string]any{"action": "upload", "value": "合同/交接单.txt", "selector": "#report", "destination": target}
	request := map[string]any{"url": desk, "profile": "trial", "project": "demo@2", "steps": []any{open, upload, map[string]any{"action": "read", "selector": "#receipt"}}}
	if !ext.valid() || ext.ValidateAction(request) != nil {
		t.Fatalf("valid profile upload denied: %v", ext.ValidateAction(request))
	}
	reject := func(args map[string]any) {
		t.Helper()
		if err := ext.ValidateAction(args); err == nil {
			t.Fatalf("accepted %+v", args)
		}
	}
	for _, override := range []map[string]any{
		{"url": target}, {"profile": "../other"}, {"owner": "123"}, {"project": "demo@0"}, {"url": "https://user:pw@work.example/desk"},
		{"attachment": map[string]any{"data": "abc"}}, {"steps": []any{upload}}, {"steps": []any{open, upload, upload}}, {"steps": []any{open}}, {"steps": []any{map[string]any{"action": "open", "value": "https://other.example/"}, upload}},
	} {
		args := maps.Clone(request)
		maps.Copy(args, override)
		reject(args)
	}
	for _, override := range []map[string]any{{"value": "../report.txt"}, {"value": "/tmp/report.txt"}, {"selector": "x >> y"}, {"destination": target + "?data=secret"}, {"destination": "https://store.example/other"}, {"destination": "https://elsewhere.example/submit"}} {
		x := maps.Clone(upload)
		maps.Copy(x, override)
		args := maps.Clone(request)
		args["steps"] = []any{open, x}
		reject(args)
	}
	missing := maps.Clone(request)
	delete(missing, "project")
	reject(missing)
	for _, bad := range []string{desk + "?auth=x", desk + "#fragment", "https://work.example:8080/submit", "https://not-allowed.example/path", "http://work.example/path", "https://work.example/../path"} {
		space.UploadTargets = []string{bad}
		if ext.valid() {
			t.Fatal("unsafe upload registration", bad)
		}
	}
	space.UploadTargets = nil
	space.SessionHosts = []string{"other.example"}
	if ext.valid() {
		t.Fatal("session origin outside allowlist")
	}
	ext.Workspace = nil
	reject(request)
}

func TestWorkspaceSandboxPolicy(t *testing.T) {
	const script = "stats_v1@2:scripts/stats.py"
	sha := strings.Repeat("a", 64)
	ext := Extension{Name: "项目", Protocol: "sandbox", Version: "2.0", Workspace: &ActionSpace{Wheels: map[string]string{"demo==1.0": sha, "demo==2.0": sha}}}
	request := map[string]any{"script": script, "project": "demo@1", "packages": "demo==2.0", "argv": []any{"--file", "文稿.txt"}}
	if !ext.valid() || ext.ValidateAction(request) != nil {
		t.Fatalf("rejected approved script: %v", ext.ValidateAction(request))
	}
	if err := ext.ValidateAction(map[string]any{"code": "print('ok')", "language": "python"}); err != nil {
		t.Fatal(err)
	}
	for _, override := range []map[string]any{
		{"script": "stats_v1:scripts/stats.py"}, {"script": "stats_v1@2:scripts/../x.py"}, {"script": "stats_v1@2:scripts/run.js"}, {"script": "stats_v1@2:scripts/.hidden/a.py"},
		{"packages": "demo==2.0,demo==1.0"}, {"packages": "demo==1.0,demo==1.0"}, {"packages": "another==1.0"}, {"packages": "demo>=1.0"}, {"packages": "demo==2.0 --extra-index-url"},
		{"language": "python"}, {"code": "print(1)"}, {"files": map[string]any{}}, {"argv": []any{"bad\ninput"}}, {"argv": []any{1}}, {"project": "demo"}, {"project": "demo@01"},
	} {
		args := maps.Clone(request)
		maps.Copy(args, override)
		if ext.ValidateAction(args) == nil {
			t.Errorf("accepted %#v", override)
		}
	}
	ext.Workspace.Wheels["demo==2.0"] = "missing"
	if ext.valid() {
		t.Fatal("unpinned wheel")
	}
	ext.Workspace = nil
	if ext.ValidateAction(request) == nil {
		t.Fatal("legacy sandbox accepted a workspace script")
	}
}
