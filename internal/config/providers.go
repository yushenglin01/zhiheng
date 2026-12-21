package config

import (
	"errors"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

type Generation struct {
	Temperature *float64 `json:"temperature,omitempty"`
	TopP        *float64 `json:"topP,omitempty"`
	MaxOutput   int      `json:"maxOutput,omitempty"`
}

func (t Generation) ValidFor(p ModelService) bool {
	if t.MaxOutput != 0 && (t.MaxOutput < 16 || t.MaxOutput > 16000 || p.OutputLimit > 0 && t.MaxOutput > p.OutputLimit || p.ContextLimit > 0 && t.MaxOutput >= p.ContextLimit) {
		return false
	}
	maxTemp := 2.0
	if p.Protocol == "anthropic" || p.Protocol == "dashscope" {
		maxTemp = 1
	}
	if f := t.Temperature; f != nil && (*f < 0 || *f > maxTemp || math.IsNaN(*f)) {
		return false
	}
	if f := t.TopP; f != nil && (*f <= 0 || *f > 1 || math.IsNaN(*f)) {
		return false
	}
	if p.Protocol == "anthropic" && t.TopP != nil && t.Temperature != nil {
		return false
	}
	return true
}

type Tariff struct {
	Input  int64 `json:"inputFenPerMillion"`
	Output int64 `json:"outputFenPerMillion"`
}
type ModelService struct {
	Reasoning         bool       `json:"reasoning,omitempty"`
	Effort            string     `json:"-"`
	Protocol          string     `json:"protocol,omitempty"`
	Discover          bool       `json:"discover,omitempty"`
	AllowedModels     []string   `json:"allowedModels,omitempty"`
	Concurrency       int        `json:"concurrency,omitempty"`
	ContextLimit      int        `json:"contextLimit,omitempty"`
	OutputLimit       int        `json:"outputLimit,omitempty"`
	Price             *Tariff    `json:"price,omitempty"`
	Tune              Generation `json:"-"`
	Modalities        []string   `json:"modalities,omitempty"`
	Stream            bool       `json:"stream,omitempty"`
	DailyRequests     int        `json:"dailyRequests,omitempty"`
	DailyOutputTokens int64      `json:"dailyOutputTokens,omitempty"`
	FailoverTo        []string   `json:"failoverTo,omitempty"`
	KnowledgeAnswers  bool       `json:"knowledgeAnswers"`
	Endpoint          string     `json:"endpoint"`
	Key               string     `json:"key"`
	Name              string     `json:"name"`
}

var providerAlias = regexp.MustCompile("^[a-z][a-z0-9_]{1,40}$")

func approvedEndpoint(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && (u.Scheme == "http" || u.Scheme == "https")
}
func (s Services) validateProviders() error {
	for alias, profile := range s.Models {
		if !providerAlias.MatchString(alias) || alias == "local" || alias == "default" || !approvedEndpoint(profile.Endpoint) || strings.TrimSpace(profile.Name) == "" || len(profile.Name) > 240 || strings.ContainsAny(profile.Name+profile.Key, "\n\r\x00") {
			return errors.New("invalid approved intranet model")
		}
	}
	aliases := []string{"default"}
	for alias := range s.Models {
		aliases = append(aliases, alias)
	}
	for _, alias := range aliases {
		p, ok := s.Provider(alias)
		if !ok {
			continue
		}
		if p.DailyOutputTokens < 0 || p.DailyOutputTokens > 1000000000000 || p.DailyRequests < 0 || p.DailyRequests > 10000000 || len(p.FailoverTo) > 16 || !approvedEndpoint(p.Endpoint) || strings.ContainsAny(p.Key+p.Name, "\r\n\x00") {
			return errors.New("invalid model service policy")
		}
		if p.Reasoning && p.Protocol != "" && p.Protocol != "openai" {
			return errors.New("reasoning requires an approved OpenAI-compatible endpoint")
		}
		if !slices.Contains([]string{"", "openai", "gemini", "anthropic", "ollama", "dashscope"}, p.Protocol) || p.Concurrency < 0 || p.Concurrency > 256 || p.OutputLimit < 0 || p.OutputLimit > 16000 || p.OutputLimit > 0 && p.OutputLimit < 16 || p.ContextLimit < 0 || p.ContextLimit > 4000000 || p.ContextLimit > 0 && (p.ContextLimit < 512 || p.OutputLimit >= p.ContextLimit) || len(p.AllowedModels) > 100 {
			return errors.New("invalid adapter or model capacity")
		}
		if p.Price != nil && (p.Price.Input < 0 || p.Price.Output < 0 || p.Price.Input > 100000000 || p.Price.Output > 100000000) {
			return errors.New("invalid model price")
		}
		for _, name := range append([]string{p.Name}, p.AllowedModels...) {
			if strings.TrimSpace(name) == "" || len(name) > 240 || strings.ContainsAny(name, "\r\n\x00") || p.Protocol == "gemini" && !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,180}$").MatchString(name) {
				return errors.New("invalid model name")
			}
		}
		for _, mode := range p.Modalities {
			if !slices.Contains([]string{"image", "audio", "video", "pdf"}, mode) || mode != "image" && p.Protocol != "gemini" && !(mode == "audio" && (p.Protocol == "" || p.Protocol == "openai")) && !(mode == "pdf" && p.Protocol == "anthropic") || p.Protocol == "dashscope" {
				return errors.New("invalid model modality")
			}
		}
		seen := map[string]bool{alias: true, "local": true}
		for _, k := range p.FailoverTo {
			if _, ok := s.Provider(k); !ok || seen[k] {
				return errors.New("invalid fallback service")
			}
			seen[k] = true
		}
	}
	return nil
}
func (s Services) Provider(alias string) (ModelService, bool) {
	if alias == "local" {
		return ModelService{Name: "local", KnowledgeAnswers: true}, true
	}
	if alias == "default" {
		return s.Model, s.Model.Endpoint != ""
	}
	v, ok := s.Models[alias]
	return v, ok
}
