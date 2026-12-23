package server

import (
	"strings"
	"testing"
)

func examplePublicSkill() publicPreview {
	doc := "---\r\nname: sample\r\nmetadata: ignore\r\n---\r\nRewrite the input.\n"
	ref := "示例正文"
	return publicPreview{publicRef: publicRef{Owner: "owner", Slug: "sample", Version: "1.0.0"}, Status: "clean", Document: doc, License: "MIT-0", Files: []publicFile{
		{Path: "SKILL.md", Size: int64(len(doc)), SHA256: tokenHash(doc)},
		{Path: "references/a.md", Size: int64(len(ref)), SHA256: tokenHash(ref), Content: ref},
		{Path: "scripts/example.py", Size: 2, SHA256: tokenHash("no")}}}
}

func TestPublicMarketPinnedTextOnly(t *testing.T) {
	v := examplePublicSkill()
	if e := v.verify(v.publicRef); e != nil {
		t.Fatal(e)
	}
	if v.Prompt != "Rewrite the input." {
		t.Fatal("unexpected document body")
	}
	p := publicInstall{publicRef: v.publicRef, Code: "hub_sample", Name: "示例", Prompt: v.Prompt, Digest: v.Digest, Reviewed: true, References: []string{"references/a.md"}}
	s, e := p.skill(v)
	if e != nil || s.Kind != "chat" || s.Active || s.ToolID != nil || len(s.Bundle.Module) != 0 || len(s.Bundle.Files) != 2 || !strings.Contains(s.Bundle.context(), "示例正文") || strings.Contains(s.Bundle.context(), v.Digest) {
		t.Fatalf("untrusted import: %+v %v", s, e)
	}
	for _, adjust := range []func(*publicInstall){
		func(x *publicInstall) { x.Digest = tokenHash("stale") },
		func(x *publicInstall) { x.Prompt += "malformed" },
		func(x *publicInstall) { x.Reviewed = false },
		func(x *publicInstall) { x.Owner = "different" },
		func(x *publicInstall) { x.Version = "2.0" },
		func(x *publicInstall) { x.References = []string{"scripts/example.py"} },
		func(x *publicInstall) { x.References = []string{"README.md"} },
		func(x *publicInstall) { x.References = []string{"references/a.md", "references/a.md"} },
	} {
		x := p
		adjust(&x)
		if _, e := x.skill(v); e == nil {
			t.Errorf("unexpected install: %+v", x)
		}
	}
	v.Files[2].SHA256 = tokenHash("changed")
	if e := v.verify(v.publicRef); e != nil {
		t.Fatal(e)
	}
	if _, e := p.skill(v); e == nil {
		t.Fatal("changed package installed")
	}
}
func TestPublicMarketRejectsInvalidPackages(t *testing.T) {
	for _, adjust := range []func(*publicPreview){
		func(x *publicPreview) { x.Owner = "other" },
		func(x *publicPreview) { x.Status = "suspicious" },
		func(x *publicPreview) { x.Document += "x" },
		func(x *publicPreview) { x.Files = x.Files[1:] },
		func(x *publicPreview) { x.Files = append(x.Files, x.Files[0]) },
		func(x *publicPreview) { x.Files[1].Content = "changed" },
		func(x *publicPreview) { x.Files[1].Path = "../SKILL.md" },
		func(x *publicPreview) { x.Files[1].Path = "scripts/x.py" },
		func(x *publicPreview) { x.Files[1].Path = "references/../../x.md" },
	} {
		x := examplePublicSkill()
		ref := x.publicRef
		adjust(&x)
		if x.verify(ref) == nil {
			t.Fatal("invalid package accepted")
		}
	}
}
