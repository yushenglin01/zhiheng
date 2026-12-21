package agent

import (
	"context"
	"regexp"
	"strings"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

var baseKey = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")

func SendKnowledge(ctx context.Context, services config.Services, actor core.Actor, base, title, content, mode string) (string, error) {
	s := services.Knowledge
	grant := s.Scopes[actor.Dept+"/"+actor.Role]
	secret := grant.Write[base]
	if !actor.Active || actor.MustChange || !baseKey.MatchString(base) || !strings.HasPrefix(s.Endpoint, "https://") || secret == "" || secret == grant.Key || (mode != "draft" && mode != "publish") {
		return "", core.Denied
	}
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			ID   string `json:"id"`
			Base string `json:"knowledge_base_id"`
		} `json:"data"`
	}
	if e := do(ctx, nil, strings.TrimRight(s.Endpoint, "/")+"/api/v1/knowledge-bases/"+base+"/knowledge/manual", secret, "X-API-Key", map[string]string{"title": title, "content": content, "status": mode}, &result); e != nil {
		return "", e
	}
	if !result.Success || result.Data.Base != base || !baseKey.MatchString(result.Data.ID) || strings.Contains(result.Data.ID, secret) || strings.Contains(result.Data.ID, grant.Key) {
		return "", core.Fail(502, "写回响应缺少有效的知识来源")
	}
	return result.Data.ID, nil
}
