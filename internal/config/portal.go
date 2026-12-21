package config

import (
	"errors"
	"slices"
	"strings"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
)

// Origin is a canonical single origin. It is used in both an HTTP header and
// postMessage checks, so paths, wildcards, lists and noncanonical ports fail.
type Portal struct {
	Name        string   `json:"name"`
	Origin      string   `json:"origin"`
	SpaceID     int64    `json:"spaceId,omitempty"`
	Departments []string `json:"departments,omitempty"`
	MinRole     string   `json:"minRole,omitempty"`
}

func (p Portal) Allows(u core.Actor) bool {
	return u.Active && !u.MustChange && p.SpaceID == u.SpaceID && (p.MinRole == "" || u.Allows(p.MinRole)) && (u.Admin() || len(p.Departments) == 0 || slices.Contains(p.Departments, u.Dept))
}
func (c Config) validatePortals() error {
	invalid := errors.New("invalid private embedding origin or portal")
	if len(c.Services.Portals) > 64 {
		return invalid
	}
	for alias, p := range c.Services.Portals {
		if !providerAlias.MatchString(alias) || p.SpaceID < 0 || p.SpaceID > 8 || !netpolicy.Origin(p.Origin, c.Demo) || strings.EqualFold(p.Origin, strings.TrimSuffix(c.PublicURL, ":443")) || p.MinRole != "" && !core.Level(p.MinRole) || !core.Text(p.Name, 48) {
			return invalid
		}
		for _, v := range p.Departments {
			if !core.Text(v, 48) {
				return invalid
			}
		}
	}
	return nil
}
