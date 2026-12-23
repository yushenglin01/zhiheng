package server

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"zhiheng/internal/config"
)

func TestProjectFileBoundaries(t *testing.T) {
	a := []byte("print('ok')")
	if err := validProjectFiles(map[string][]byte{"交付/a.py": a, "交付/b.py": {}, "other": bytes.Repeat([]byte{'x'}, 192<<10)}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"", "/etc/passwd", "../a", "a/../../a", "x//a", "a/.b", "a.", "a ", "C:\\a", "a\x00b", "__proto__/a", "a/constructor", "a/b/c/d/e/f/g", strings.Repeat("x", 81)} {
		if validProjectFiles(map[string][]byte{p: a}) == nil {
			t.Fatal("path accepted", p)
		}
	}
	many := map[string][]byte{}
	for i := range 33 {
		many[fmt.Sprint(i)] = a
	}
	for _, bad := range []map[string][]byte{nil, {"a": nil}, {"a": a, "A": a}, {"a": a, "a/b": a}, {"x/a": a, "X": a}, {"x": make([]byte, 192<<10+1)}, {"x": make([]byte, 160<<10), "y": make([]byte, 100<<10)}, many} {
		if validProjectFiles(bad) == nil {
			t.Fatal("invalid file set accepted")
		}
	}
}

func TestMarketScriptsRequireIndependentOptInAndDigest(t *testing.T) {
	v := examplePublicSkill()
	file := &v.Files[2]
	file.Content = "print('only in sandbox')\n"
	file.Script = true
	file.Size = int64(len(file.Content))
	file.SHA256 = tokenHash(file.Content)
	if err := v.verify(v.publicRef); err != nil {
		t.Fatal(err)
	}
	p := publicInstall{publicRef: v.publicRef, Name: "合成", Code: "demo_test", Prompt: v.Prompt, Reviewed: true, Digest: v.Digest}
	s, err := p.skill(v)
	if err != nil || s.Bundle.Files[file.Path] != "" {
		t.Fatal("script was selected by default", err)
	}
	p.References = []string{file.Path}
	if _, err = p.skill(v); err == nil {
		t.Fatal("script saved as reference")
	}
	p.References = nil
	p.Scripts = []string{file.Path}
	if _, err = p.skill(v); err == nil {
		t.Fatal("script did not require review")
	}
	p.ReviewScripts = true
	s, err = p.skill(v)
	if err != nil || s.Active || s.Bundle.Files[file.Path] != file.Content || strings.Contains(s.Bundle.context(), "only in sandbox") {
		t.Fatal("script in model context or enabled", err)
	}
	p.Scripts = append(p.Scripts, file.Path)
	if _, err = p.skill(v); err == nil {
		t.Fatal("duplicate script")
	}
	file.Content += " "
	if err = v.verify(v.publicRef); err == nil {
		t.Fatal("changed file accepted")
	}
}

func TestCrewExactAssetScope(t *testing.T) {
	c := testCrew()
	c.Skills[1].Workspace = &config.ActionSpace{}
	c.Skills = append(c.Skills, crewSkill{Kind: "browser", SkillID: 10, Workspace: &config.ActionSpace{}})
	c.Assets = &crewAssets{Project: "demo@2", Script: "report@3:scripts/main.py", Packages: "abc==1", Profile: "demo", Upload: "r.txt", Destination: "https://store.example/submit"}
	ok := workOrder{SkillID: 9, Arguments: obj{"script": c.Assets.Script}}
	if err := c.scopeOrder(&ok); err != nil || ok.Arguments["project"] != "demo@2" || ok.Arguments["packages"] != "abc==1" {
		t.Fatal(ok, err)
	}
	for _, args := range []obj{{"script": "other@1:scripts/main.py"}, {"project": "demo@1"}, {"packages": "abc==2"}} {
		if c.scopeOrder(&workOrder{SkillID: 9, Arguments: args}) == nil {
			t.Fatal("approved an unbound resource")
		}
	}
	upload := func(name, target string) workOrder {
		return workOrder{SkillID: 10, Arguments: obj{"steps": []any{obj{"action": "upload", "value": name, "destination": target}}}}
	}
	good := upload("r.txt", c.Assets.Destination)
	if err := c.scopeOrder(&good); err != nil || good.Arguments["project"] != "demo@2" || good.Arguments["profile"] != "demo" {
		t.Fatal(good, err)
	}
	for _, task := range []workOrder{upload("s.txt", c.Assets.Destination), upload("r.txt", "https://store.example/different"), {SkillID: 10, Arguments: obj{"profile": "other"}}, {SkillID: 10, Arguments: obj{"project": "demo@2"}}} {
		if c.scopeOrder(&task) == nil {
			t.Fatal("out-of-scope web task", task)
		}
	}
}

func TestWorkspaceApprovalPins(t *testing.T) {
	sha := strings.Repeat("1", 64)
	space := &config.ActionSpace{Wheels: map[string]string{"demo==1": sha, "demo==2": sha, "other==1": sha}}
	p := labProject{Packages: map[string]string{"demo==1": sha, "other==1": sha}}
	if err := p.resolveWheels(space, "demo==2"); err != nil || len(p.Packages) != 2 || p.Packages["demo==2"] != sha || p.Packages["other==1"] != sha || p.Packages["demo==1"] != "" {
		t.Fatal(p.Packages, err)
	}
	space.Wheels["other==1"] = strings.Repeat("2", 64)
	if p.resolveWheels(space, "") == nil {
		t.Fatal("altered inherited dependency digest")
	}
	info := reviewWorkspace(nil, runSummary{Action: "sandbox", Arguments: `{"packages":"demo==1"}`}, space, false)
	if info["pins"].(map[string]string)["demo==1"] != sha {
		t.Fatal(info)
	}
}
