package config

import (
	"testing"
	"zhiheng/internal/core"
)

func TestOnlyPublishedMedia(t *testing.T) {
	c := MediaService{Endpoint: "https://inference/v1", Key: "internal-fixture-secret", Name: "测试", Model: "model", Kind: "image", Protocol: "openai", Departments: []string{"华东"}}
	u := core.Actor{ID: 1, Active: true, Role: "member", Dept: "华东"}
	if !c.valid() || !c.Allows(u) {
		t.Fatal("denied valid configuration")
	}
	u.Dept = "华北"
	if c.Allows(u) {
		t.Fatal("scope")
	}
	for _, url := range []string{"http://internal", "https://user:access@internal", "https://internal?key=secret", "file:///anything"} {
		p := c
		p.Endpoint = url
		if p.valid() {
			t.Fatal(url)
		}
	}
	p := c
	p.Kind = "tts"
	if p.valid() {
		t.Fatal("no voice")
	}
	p.Voices = []string{"qing"}
	if !p.valid() {
		t.Fatal("voice rejected")
	}
	c.Protocol = "comfyui"
	c.InputNode = "1"
	c.OutputNode = "2"
	c.InputKey = "text"
	c.FilesKey = "images"
	c.Graph = map[string]map[string]any{"1": {"inputs": map[string]any{"text": ""}}, "2": {}}
	if !c.valid() {
		t.Fatal("valid graph")
	}
	c.Graph["1"]["inputs"] = map[string]any{"text": []any{"2", 0}}
	if c.valid() {
		t.Fatal("overwrites a workflow edge")
	}
}
