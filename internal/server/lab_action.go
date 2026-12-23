package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type labCommit struct {
	Project labProject
	Files   map[string][]byte
}

func (c *labCommit) apply(tx *gorm.DB, d AgentRun) error {
	p := c.Project
	if p.ID == 0 || p.OwnerID != d.UserID || d.ReviewBy == nil || *d.ReviewBy == d.UserID {
		return core.Denied
	}
	if e := validProjectFiles(c.Files); e != nil {
		return e
	}
	// Compare-and-swap only after the runner's final authorization and cancel
	// check. The file snapshot and the successful job commit together.
	res := tx.Model(&labProject{}).Where("id=? AND owner_id=? AND revision=? AND NOT archived", p.ID, p.OwnerID, p.Revision).
		Updates(obj{"files": gorm.Expr("?::jsonb", core.JSON(c.Files)), "packages": gorm.Expr("?::jsonb", core.JSON(p.Packages)), "revision": p.Revision + 1, "last_run": d.ID})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return core.Fail(409, "项目已被其他操作修改，本次结果未写入")
	}
	return nil
}

func labGrant(who core.Actor, agentID int64, required ...string) bool {
	if !slices.ContainsFunc(who.Access.Grants, func(g core.Grant) bool {
		if g.Agents != nil && !slices.Contains(g.Agents, agentID) {
			return false
		}
		for _, code := range required {
			if !g.Has(code) {
				return false
			}
		}
		return true
	}) {
		return false
	}
	for _, code := range required {
		if !agentAllowed(who, agentID, code) {
			return false
		}
	}
	return true
}

// Build the worker-only payload from the currently authorized owner and the
// exact project/script versions seen by the approver. Never accept private
// fields from user input and never put the whole project in the run record.
func labInput(tx *gorm.DB, u core.Actor, agentID int64, ext *config.Extension, args obj, history bool) (obj, *labCommit, error) {
	if ext == nil || ext.Workspace == nil {
		return args, nil, nil
	}
	required := []string{"ai:agent:run", "ai:tool:execute", ext.Permission()}
	project, _ := args["project"].(string)
	profile, _ := args["profile"].(string)
	script, _ := args["script"].(string)
	packages, _ := args["packages"].(string)
	if profile != "" {
		required = append(required, "ai:tool:session")
	}
	if project != "" || packages != "" {
		required = append(required, "ai:tool:project")
	}
	if project != "" && ext.Protocol == "browser" {
		required = append(required, "ai:tool:upload")
	}
	if script != "" {
		required = append(required, "ai:tool:package")
	}
	if !labGrant(u, agentID, required...) {
		return nil, nil, core.Denied
	}
	if history {
		return nil, nil, nil
	}
	input := maps.Clone(args)
	input["workspace"] = true
	if script != "" {
		lang, body, e := lookupScript(tx, script)
		if e != nil {
			return nil, nil, e
		}
		input["language"] = lang
		input["code"] = body
		input["sourceHash"] = tokenHash(body)
	}
	var p labProject
	if project != "" {
		var e error
		p, e = lookupProject(tx, u.ID, project)
		if e != nil {
			return nil, nil, e
		}
	}
	if ext.Protocol == "browser" {
		if profile != "" {
			input["owner"] = fmt.Sprint(u.ID)
		}
		if project != "" {
			steps, _ := args["steps"].([]any)
			for _, raw := range steps {
				step := raw.(map[string]any)
				if step["action"] != "upload" {
					continue
				}
				name := step["value"].(string)
				data, ok := p.Files[name]
				if !ok || len(data) == 0 {
					return nil, nil, core.Bad("请选择该版本中非空的项目文件")
				}
				input["attachment"] = obj{"name": name, "data": data, "sha256": tokenHash(string(data))}
			}
			if input["attachment"] == nil {
				return nil, nil, core.Denied
			}
		}
		return input, nil, nil
	}
	if e := p.resolveWheels(ext.Workspace, packages); e != nil {
		return nil, nil, e
	}
	if len(p.Packages) > 0 {
		input["pins"] = p.Packages
	}
	if project == "" {
		return input, nil, nil
	}
	input["files"] = p.Files
	return input, &labCommit{Project: p}, nil
}

// Use the same dependency selection for approval, dispatch and commit.
func (p *labProject) resolveWheels(space *config.ActionSpace, packages string) error {
	if p.Packages == nil {
		p.Packages = map[string]string{}
	}
	if packages != "" {
		for _, key := range strings.Split(packages, ",") {
			name, _, _ := strings.Cut(key, "==")
			for old := range p.Packages {
				if strings.HasPrefix(old, name+"==") && old != key {
					delete(p.Packages, old)
				}
			}
			p.Packages[key] = space.Wheels[key]
		}
	}
	for key, digest := range p.Packages {
		if digest == "" || space.Wheels[key] != digest || len(p.Packages) > 6 {
			return core.Bad("项目依赖已变更、停用或超限，请检查并重置依赖")
		}
	}
	return nil
}

// Show what an approval will run or transmit. No login cookie, file body
// or other private project file appears in this response.
func reviewWorkspace(db *gorm.DB, row runSummary, space *config.ActionSpace, source bool) obj {
	var args obj
	info := obj{"workspace": true}
	if json.Unmarshal([]byte(row.Arguments), &args) != nil {
		return info
	}
	if key, _ := args["script"].(string); key != "" {
		_, body, e := lookupScript(db, key)
		if e != nil {
			info["stale"] = true
			return info
		}
		info["sha256"] = tokenHash(body)
		if source {
			info["source"] = body
		}
	}
	var p labProject
	if key, _ := args["project"].(string); key != "" {
		var e error
		p, e = lookupProject(db, row.UserID, key)
		if e != nil {
			info["stale"] = true
			return info
		}
		info["count"] = len(p.Files)
		if row.Action == "browser" {
			steps, _ := args["steps"].([]any)
			for _, item := range steps {
				s, _ := item.(obj)
				if s["action"] != "upload" {
					continue
				}
				name, _ := s["value"].(string)
				data, ok := p.Files[name]
				if !ok {
					info["stale"] = true
					return info
				}
				info["sha256"] = tokenHash(string(data))
				info["size"] = len(data)
			}
		}
	}
	if row.Action == "sandbox" {
		packages, _ := args["packages"].(string)
		if p.resolveWheels(space, packages) != nil {
			info["stale"] = true
		} else if len(p.Packages) > 0 {
			info["pins"] = p.Packages
		}
	}
	return info
}

func checkLab(tx *gorm.DB, u core.Actor, d AgentRun, c workerConfig, declining bool) error {
	args, e := decodeArguments(d, c)
	if e != nil {
		return e
	}
	if c.MCP.Extension == nil || c.MCP.Extension.Workspace == nil {
		return nil
	}
	_, _, e = labInput(tx, u, d.AgentID, c.MCP.Extension, args, declining || d.State == "succeeded" || d.State == "cancelled" || d.State == "failed" || d.State == "denied" || d.State == "rejected" || d.State == "expired")
	return e
}
