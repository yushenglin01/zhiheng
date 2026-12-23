package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
)

func decodeArguments(d AgentRun, c workerConfig) (map[string]any, error) {
	var args map[string]any
	if d.ToolArguments != "" {
		if d.Kind != "tool" || json.Unmarshal([]byte(d.ToolArguments), &args) != nil {
			return nil, core.Denied
		}
	}
	if d.Kind == "tool" && c.MCP.Extension.IsAction() {
		if d.TokenID != nil || d.EmbedID != nil || d.FlowRunID != nil || (d.Delegation != "" && d.Delegation != "ai:team:run" && d.Delegation != "ai:goal:run" && d.Delegation != "ai:plan:run") {
			return nil, core.Denied
		}
		return args, c.MCP.Extension.ValidateAction(args)
	}
	if d.Kind == "tool" && c.MCP.Extension != nil {
		if len(args) > 0 && (d.BoardID != nil || d.TokenID != nil || d.FlowRunID != nil || d.Delegation != "") {
			return nil, core.Denied
		}
		_, e := extensions.ParseOptions(*c.MCP.Extension, args)
		return args, e
	}
	if d.Kind == "tool" && c.MCP.Tools[c.Tool.Remote].ValidateArguments(args) != nil {
		return nil, core.Bad("请依据工具定义填写参数，不可覆写身份或输入映射")
	}
	return args, nil
}

type routeChoice struct {
	SkillID int64  `json:"skillId"`
	Name    string `json:"name"`
	Match   string `json:"match"`
	Score   int    `json:"-"`
}

func routeScore(name, question string, d config.MCPDefinition) (score int, match string) {
	q := strings.ToLower(question)
	for _, k := range append([]string{name}, d.Keywords...) {
		if n := utf8.RuneCountInString(k); n > score && strings.Contains(q, strings.ToLower(k)) {
			score, match = n, k
		}
	}
	return
}

// No external model sees a tool-selection request. A tie always requires an
// explicit choice. Invocation uses the same approval and authorization flow.
func (a *App) routeTool(r *request) (any, error) {
	var body struct {
		Question string `json:"question"`
	}
	if e := r.BindJSON(&body); e != nil {
		return nil, e
	}
	if !core.Text(body.Question, 700) {
		return nil, core.Bad("请输入单行工具请求")
	}
	if _, e := agentIdentity(r.Actor, r.ID(), "tool"); e != nil {
		return nil, e
	}
	var emp assistant
	if e := r.DB.Where("active AND requires_review").First(&emp, r.ID()).Error; e != nil {
		return nil, e
	}
	best := routeChoice{}
	tied := false
	for _, id := range emp.skillIDs() {
		c, _, e := a.resolveEmployee(r.DB, r.Actor, emp.ID, id)
		if e != nil || c.Skill.Kind != "tool" {
			continue
		}
		if c.MCP.Discovery == "manual" || c.MCP.Discovery == "menu" {
			continue
		}
		points, k := routeScore(c.Skill.Name, body.Question, c.MCP.Tools[c.Tool.Remote])
		if points > best.Score {
			best = routeChoice{SkillID: id, Name: c.Skill.Name, Score: points, Match: k}
			tied = false
		} else if points == best.Score {
			tied = true
		}
	}
	if tied || best.Score == 0 {
		return obj{"matched": false}, nil
	}
	mode, err := decide(r.DB, "routing", "suggest", map[bool]string{true: "brief", false: "specific"}[best.Score <= 2])
	if err != nil {
		return nil, err
	}
	if mode == "choose" {
		return obj{"matched": false}, nil
	}
	if e := r.Audit(r.DB, "ai.tool.route", fmt.Sprintf("#%d · #%d", emp.ID, best.SkillID)); e != nil {
		return nil, e
	}
	return obj{"matched": true, "choice": best}, nil
}
