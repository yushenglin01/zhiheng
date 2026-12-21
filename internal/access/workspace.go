package access

import (
	"slices"
	"strings"
	"zhiheng/internal/core"
)

// A space manages its business resources and local grants. Login identities,
// passwords, global sessions and membership are control-plane operations only.
func SpaceGrants(u core.Actor, grants []core.Grant) ([]core.Grant, error) {
	if u.SpaceID < 1 || u.Admin() != (u.SpaceRole == "admin" || u.SpaceRole == "owner") {
		return nil, core.Denied
	}
	switch u.SpaceRole {
	case "owner", "admin", "custom":
	case "member", "viewer":
		g := core.Grant{Code: "space_" + u.SpaceRole, Scope: "department", Clearance: "member", Codes: []string{"bi:query:execute", "bi:overview:view", "bi:ask:execute", "knowledge:document:view", "knowledge:document:search", "ai:agent:view", "ai:agent:run", "ai:run:view"}}
		if u.SpaceRole == "member" {
			for _, v := range append(Builtin("member").Codes, "ai:agent:memory", "ai:agent:attach", "ai:run:cancel", "ai:library:curate", "ai:goal:view", "ai:goal:run", "ai:plan:view", "ai:plan:run", "knowledge:document:create", "knowledge:document:update") {
				if !slices.Contains(g.Codes, v) {
					g.Codes = append(g.Codes, v)
				}
			}
		}
		grants = []core.Grant{g}
	default:
		return nil, core.Denied
	}
	for i, g := range grants {
		grants[i].Codes = slices.DeleteFunc(slices.Clone(g.Codes), func(c string) bool {
			return strings.HasPrefix(c, "system:user:") && c != "system:user:view" || strings.HasPrefix(c, "system:session:") || strings.HasPrefix(c, "system:login:")
		})
	}
	return grants, nil
}
