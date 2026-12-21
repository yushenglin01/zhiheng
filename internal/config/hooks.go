package config

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"zhiheng/internal/core"
)

type Webhook struct {
	Endpoint    string   `json:"endpoint"`
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	MinRole     string   `json:"minRole,omitempty"`
	Departments []string `json:"departments,omitempty"`
}

func (h Webhook) Allows(u core.Actor) bool {
	return u.Active && !u.MustChange && (h.MinRole == "" || u.Allows(h.MinRole)) && (u.Admin() || len(h.Departments) == 0 || slices.Contains(h.Departments, u.Dept))
}
func (h Webhook) Secret() ([]byte, error) {
	value, ok := strings.CutPrefix(h.Key, "whsec_")
	raw, e := base64.StdEncoding.Strict().DecodeString(value)
	if !ok || e != nil || len(raw) != 32 || strings.ContainsAny(value, "\r\n") {
		return nil, errors.New("invalid webhook key")
	}
	return raw, nil
}
func (s Services) validateHooks() error {
	if len(s.Hooks) > 64 {
		return errors.New("too many endpoints")
	}
	for alias, h := range s.Hooks {
		if _, e := h.Secret(); e != nil || !providerAlias.MatchString(alias) || !approvedEndpoint(h.Endpoint) || !strings.HasPrefix(h.Endpoint, "https://") || !core.Text(h.Name, 48) || h.MinRole != "" && !core.Level(h.MinRole) {
			return errors.New("invalid internal webhook")
		}
		for _, d := range h.Departments {
			if !core.Text(d, 48) {
				return errors.New("invalid webhook department")
			}
		}
	}
	return nil
}
