package config

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"zhiheng/internal/core"
)

type MediaService struct {
	Endpoint    string                    `json:"endpoint"`
	Key         string                    `json:"key"`
	Name        string                    `json:"name"`
	Kind        string                    `json:"kind"`
	Protocol    string                    `json:"protocol"`
	Model       string                    `json:"model,omitempty"`
	Voices      []string                  `json:"voices,omitempty"`
	B64         bool                      `json:"b64,omitempty"`
	Daily       int                       `json:"daily,omitempty"`
	Departments []string                  `json:"departments,omitempty"`
	MinRole     string                    `json:"minRole,omitempty"`
	Graph       map[string]map[string]any `json:"graph,omitempty"`
	InputNode   string                    `json:"inputNode,omitempty"`
	InputKey    string                    `json:"inputKey,omitempty"`
	OutputNode  string                    `json:"outputNode,omitempty"`
	FilesKey    string                    `json:"filesKey,omitempty"`
}

func (s MediaService) Allows(a core.Actor) bool {
	return a.Active && (s.MinRole == "" || a.Allows(s.MinRole)) && (a.Admin() || len(s.Departments) == 0 || slices.Contains(s.Departments, a.Dept))
}

var mediaName = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func (s MediaService) valid() bool {
	if !approvedEndpoint(s.Endpoint) || !strings.HasPrefix(s.Endpoint, "https://") || len(s.Key) < 16 || strings.ContainsAny(s.Key, "\r\n\x00") || !core.Text(s.Name, 48) || s.Daily < 0 || s.Daily > 500 || s.MinRole != "" && !core.Level(s.MinRole) {
		return false
	}
	for _, d := range s.Departments {
		if !core.Text(d, 48) {
			return false
		}
	}
	if s.Kind == "tts" && (len(s.Voices) == 0 || len(s.Voices) > 32) || s.Kind != "tts" && len(s.Voices) > 0 {
		return false
	}
	for _, v := range s.Voices {
		if !mediaName.MatchString(v) {
			return false
		}
	}
	switch s.Protocol {
	case "openai":
		return slices.Contains([]string{"image", "edit", "tts", "stt"}, s.Kind) && core.Text(s.Model, 128) && len(s.Graph) == 0
	case "comfyui":
		if !slices.Contains([]string{"image", "music", "video", "model3d"}, s.Kind) || !mediaName.MatchString(s.FilesKey) || !mediaName.MatchString(s.InputKey) || s.Graph[s.OutputNode] == nil {
			return false
		}
		raw, e := json.Marshal(s.Graph)
		if e != nil || len(raw) > 512<<10 {
			return false
		}
		values, ok := s.Graph[s.InputNode]["inputs"].(map[string]any)
		if !ok {
			return false
		}
		_, ok = values[s.InputKey].(string)
		return ok
	}
	return false
}
func (s Services) validateMedia() error {
	if len(s.Media) > 64 {
		return errors.New("too many media providers")
	}
	for alias, c := range s.Media {
		if !providerAlias.MatchString(alias) || !c.valid() {
			return errors.New("invalid internal media configuration")
		}
	}
	return nil
}
