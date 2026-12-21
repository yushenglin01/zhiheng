package config

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type ToolParam struct {
	Type       string               `json:"type"`
	Label      string               `json:"label,omitempty"`
	Required   bool                 `json:"required,omitempty"`
	Enum       []string             `json:"enum,omitempty"`
	Minimum    *float64             `json:"minimum,omitempty"`
	Maximum    *float64             `json:"maximum,omitempty"`
	Items      *ToolParam           `json:"items,omitempty"`
	Properties map[string]ToolParam `json:"properties,omitempty"`
}

func (p MCPService) validTransport() bool {
	if p.Transport == "stdio" {
		return p.Endpoint == "" && p.Key == "" && p.PostPath == "" && providerAlias.MatchString(p.Module) && regexp.MustCompile("^[a-f0-9]{64}$").MatchString(p.Digest)
	}
	if p.Module != "" || p.Digest != "" || !approvedEndpoint(p.Endpoint) || !strings.HasPrefix(p.Endpoint, "https://") {
		return false
	}
	if p.PostPath == "" {
		return true
	}
	return p.Transport == "sse" && regexp.MustCompile("^/[a-zA-Z0-9_./-]{1,250}$").MatchString(p.PostPath) && !strings.Contains(p.PostPath, "..") && !strings.Contains(p.PostPath, "//")
}
func validKey(s string) bool {
	return mcpName.MatchString(s) && !slices.Contains([]string{"constructor", "prototype", "__proto__"}, s)
}
func (v MCPDefinition) validParams() bool {
	if v.PeerSkill != "" {
		if len(v.Params) != 0 || v.Login != "" || v.Input != "" || v.Department != "" {
			return false
		}
		v.Input, v.Login, v.Department = "text", "local", "localDept"
	}
	if len(v.Keywords) > 12 || len(v.Params) > 16 || !validKey(v.Input) || !validKey(v.Login) || !validKey(v.Department) {
		return false
	}
	for _, k := range v.Keywords {
		if strings.TrimSpace(k) == "" || len(k) > 80 || strings.ContainsAny(k, "\n\r\x00") {
			return false
		}
	}
	count := 0
	for name, p := range v.Params {
		if !validKey(name) || name == v.Input || name == v.Login || name == v.Department || !p.valid(0, &count) {
			return false
		}
	}
	return true
}
func (v ToolParam) valid(depth int, n *int) bool {
	(*n)++
	if depth > 4 || *n > 64 || len(v.Label) > 200 || strings.ContainsAny(v.Label, "\r\n\x00") {
		return false
	}
	if v.Type != "array" && v.Items != nil || v.Type != "object" && v.Properties != nil || v.Type != "string" && len(v.Enum) > 0 || v.Type != "integer" && v.Type != "number" && (v.Minimum != nil || v.Maximum != nil) {
		return false
	}
	switch v.Type {
	case "string":
		if len(v.Enum) > 40 {
			return false
		}
		for _, s := range v.Enum {
			if strings.TrimSpace(s) == "" || len(s) > 240 || strings.ContainsAny(s, "\r\n\x00") {
				return false
			}
		}
		return true
	case "integer", "number":
		return v.Minimum == nil || v.Maximum == nil || *v.Minimum <= *v.Maximum
	case "boolean":
		return true
	case "array":
		return v.Items != nil && v.Items.valid(depth+1, n)
	case "object":
		if len(v.Properties) == 0 {
			return false
		}
		for k, p := range v.Properties {
			if !validKey(k) || !p.valid(depth+1, n) {
				return false
			}
		}
		return true
	}
	return false
}
func (v ToolParam) accept(x any) bool {
	switch v.Type {
	case "string":
		s, ok := x.(string)
		return ok && utf8.RuneCountInString(s) <= 2000 && !strings.ContainsRune(s, 0) && (!v.Required || strings.TrimSpace(s) != "") && (len(v.Enum) == 0 || slices.Contains(v.Enum, s))
	case "boolean":
		_, ok := x.(bool)
		return ok
	case "number", "integer":
		n, ok := x.(float64)
		return ok && math.Abs(n) <= 9007199254740991 && (v.Type != "integer" || math.Trunc(n) == n) && (v.Minimum == nil || n >= *v.Minimum) && (v.Maximum == nil || n <= *v.Maximum)
	case "array":
		rows, ok := x.([]any)
		if !ok || len(rows) > 64 || v.Items == nil {
			return false
		}
		for _, item := range rows {
			if !v.Items.accept(item) {
				return false
			}
		}
		return true
	case "object":
		fields, ok := x.(map[string]any)
		return ok && checkFields(v.Properties, fields)
	}
	return false
}
func checkFields(spec map[string]ToolParam, args map[string]any) bool {
	for k, v := range args {
		p, ok := spec[k]
		if !ok || !p.accept(v) {
			return false
		}
	}
	for k, p := range spec {
		if _, ok := args[k]; !ok && p.Required {
			return false
		}
	}
	return true
}
func (v MCPDefinition) ValidateArguments(args map[string]any) error {
	data, e := json.Marshal(args)
	if e != nil || len(data) > 16384 || !v.validParams() || !checkFields(v.Params, args) {
		return errors.New("arguments mismatch")
	}
	return nil
}
