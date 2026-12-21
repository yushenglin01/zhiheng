package server

import (
	"fmt"
	"net/http"
	"strings"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func (a *App) docsHome(r *request) (any, error) {
	if !a.Cfg.Services.OpenAPI.Enabled {
		return nil, core.Missing
	}
	http.Redirect(r.Writer, r.Request, "/developer?docs=1", http.StatusSeeOther)
	return nil, nil
}
func (a *App) schemaDocument(r *request) (any, error) {
	c := a.Cfg.Services.OpenAPI
	if !c.Enabled {
		return nil, core.Missing
	}
	interactive := c.Interactive && r.Actor.Can("ai:developer:try") && r.Actor.Can(issueCode)
	base := "/api"
	if a.spaceID > 0 {
		base += fmt.Sprintf("/w/%d", a.spaceID)
	}
	if err := store.Fresh(r.DB, r.Actor); err != nil {
		return nil, err
	}
	return openSpecification(base, interactive, a.Cfg.Services.A2A), nil
}

type operationDoc struct {
	id, title, note string
	input, output   obj
	example         obj
}

func fields(props obj, required ...string) obj {
	s := obj{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}
func shape(t string) obj  { return obj{"type": t} }
func textLimit(n int) obj { return obj{"type": "string", "minLength": 1, "maxLength": n} }
func sequence(s obj) obj  { return obj{"type": "array", "items": s} }
func apiDocuments() map[string]operationDoc {
	id := obj{"type": "integer", "minimum": 1, "format": "int64"}
	str, boolean := shape("string"), shape("boolean")
	date := obj{"type": "string", "format": "date"}
	plan := fields(obj{"sourceId": id, "metrics": obj{"type": "array", "items": str, "minItems": 1, "maxItems": 8, "uniqueItems": true}, "group": str, "from": date, "to": date, "filterBy": str, "filterValue": textLimit(120), "version": id}, "sourceId", "metrics", "from", "to")
	result := fields(obj{"plan": shape("object"), "version": id, "title": str, "scope": str, "sourceName": str, "asOf": obj{"type": "string", "format": "date-time"}, "metrics": sequence(shape("object")), "rows": sequence(shape("object")), "total": shape("object"), "limited": boolean}, "rows", "total", "version")
	run := fields(obj{"id": id, "agentId": id, "kind": str, "state": str, "agentName": str, "detail": str}, "id", "state")
	hit := fields(obj{"id": str, "source": str, "title": str, "content": str, "page": id, "paragraph": id})
	signal := obj{"type": "string", "pattern": "^[a-zA-Z0-9_.:-]{1,96}$"}
	rpcID := obj{"oneOf": []obj{str, shape("integer")}}
	rpc := fields(obj{"jsonrpc": obj{"const": "2.0"}, "method": obj{"type": "string", "enum": []string{"message/send", "message/stream", "tasks/get", "tasks/cancel", "tasks/resubscribe"}}, "id": rpcID, "params": shape("object")}, "jsonrpc", "method", "id", "params")
	return map[string]operationDoc{
		"POST /api/query":             {"query", "指标取数", "仅限获准的指标和维度。起止日期均包含在内，最多 366 天。禁止导出。", plan, result, obj{"sourceId": 1, "metrics": []string{"sales"}, "group": "day", "from": "2026-01-01", "to": "2026-01-07"}},
		"POST /api/ask":               {"ask", "自然语言问数", "每次请求新建会话。只使用令牌范围内的数据源。", fields(obj{"sourceId": id, "question": textLimit(700)}, "sourceId", "question"), fields(obj{"conversation": shape("object"), "message": shape("object"), "result": result}), obj{"sourceId": 1, "question": "本月收入趋势"}},
		"POST /api/search":            {"search", "知识检索", "只检索本人有权读取的资料。生成回答可能使用内网模型额度。", fields(obj{"query": textLimit(500), "answer": boolean}, "query"), fields(obj{"items": sequence(hit), "warning": str, "quotes": sequence(shape("object"))}), obj{"query": "费用报销", "answer": false}},
		"POST /api/ai/agents/:id/run": {"submitEmployee", "提交员工任务", "可能等待审批。key 用于去重，复用时需保持参数不变。数据技能还需 ask，知识技能还需 search。", fields(obj{"question": textLimit(4000), "key": obj{"type": "string", "pattern": "^[a-zA-Z0-9_-]{16,64}$"}, "skillId": id, "sourceId": id}, "question", "key"), run, obj{"question": "汇总当前计划", "key": "example-request-001"}},
		"GET /api/ai/runs/:id":        {"readEmployee", "读取员工任务", "仅限同一令牌提交的任务。审批期间 state 为 pending。", nil, fields(obj{"run": run, "question": str, "answer": fields(obj{"text": str, "result": result, "evidence": shape("object")})}, "run"), nil},
		"POST /api/ai/events":         {"emitEvent", "提交业务事件", "真实触发已启用的流程。eventId 用于业务去重。", fields(obj{"eventId": signal, "topic": signal, "content": textLimit(500), "channel": signal, "sender": textLimit(96), "bot": boolean}, "eventId", "topic"), fields(obj{"receipts": sequence(id)}), obj{"eventId": "qa-event-001", "topic": "qa.notice", "content": "联调测试"}},
		"GET /api/a2a/card":           {"getCard", "读取 A2A 名片", "匿名名片不含可用员工。携带令牌后返回可调员工。", nil, fields(obj{"name": str, "protocolVersion": str, "url": str, "skills": sequence(shape("object"))}, "name", "skills"), nil},
		"POST /api/a2a":               {"a2a", "A2A 任务", "JSON-RPC 2.0。使用名片中的 skillId 发起单轮请求，按任务编号查询或取消。流式方法返回 SSE。", rpc, fields(obj{"id": rpcID, "jsonrpc": str, "result": shape("object"), "error": shape("object")}), obj{"id": "request-1", "jsonrpc": "2.0", "method": "message/send", "params": obj{"message": obj{"messageId": "example-001", "role": "user", "kind": "message", "metadata": obj{"skillId": "1"}, "parts": textPart("整理工作计划")}}}},
	}
}

// Generate from the same allowlist as bearer authorization. Session-only
// screens, internal maintenance and unsupported paths are intentionally absent.
func openSpecification(base string, interactive, peer bool) obj {
	paths := obj{}
	docs := apiDocuments()
	fault := fields(obj{"error": shape("string"), "requestId": shape("string")}, "error", "requestId")
	for key, scope := range tokenMethods {
		doc, ok := docs[key]
		if !ok || strings.Contains(key, "/a2a") && !peer {
			continue
		}
		verb, path, _ := strings.Cut(key, " ")
		path = strings.ReplaceAll(strings.TrimPrefix(path, "/api"), ":id", "{id}")
		output := obj{"application/json": obj{"schema": doc.output}}
		if doc.id == "a2a" {
			output["text/event-stream"] = obj{"schema": shape("string")}
		}
		answers := obj{"200": obj{"description": "成功响应", "content": output}}
		for status, label := range map[string]string{"400": "输入格式错误", "401": "令牌无效或已过期", "403": "没有操作或数据权限", "404": "资源不可用", "409": "版本或请求冲突", "429": "调用过于频繁", "default": "服务异常"} {
			answers[status] = obj{"description": label, "content": obj{"application/json": obj{"schema": obj{"$ref": "#/components/schemas/Error"}}}}
		}
		op := obj{"operationId": doc.id, "summary": doc.title, "description": doc.note, "x-scope": scope, "tags": []string{scope}, "responses": answers}
		if doc.id == "getCard" {
			op["security"] = []obj{{}, {"personalToken": []string{}}}
		}
		if strings.Contains(path, "{id}") {
			op["parameters"] = []obj{{"in": "path", "name": "id", "required": true, "schema": obj{"type": "integer", "format": "int64", "minimum": 1}}}
		}
		if doc.input != nil {
			doc.input["additionalProperties"] = false
			op["requestBody"] = obj{"required": true, "content": obj{"application/json": obj{"schema": doc.input, "example": doc.example}}}
		}
		paths[path] = obj{strings.ToLower(verb): op}
	}
	return obj{"openapi": "3.1.0", "info": obj{"title": "知衡 · 内网集成接口", "version": config.Version, "description": "面向个人令牌的业务接口。使用专用最小权限令牌，避免携带浏览器 Cookie。"}, "servers": []obj{{"url": base}}, "x-interactive": interactive, "paths": paths, "security": []obj{{"personalToken": []string{}}}, "components": obj{"schemas": obj{"Error": fault}, "securitySchemes": obj{"personalToken": obj{"type": "http", "scheme": "bearer"}}}}
}
