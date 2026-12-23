// QA-only HTTPS contract fixture, reachable solely on the disposable
// test project's internal network. It is never built into a shipping image.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"zhiheng/sdk/delegation"

	"github.com/golang-jwt/jwt/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"
)

const issuer = "https://fixture:9443"
const evidence = "订单在财务确认收款后计入日报。"

type grant struct{ Nonce, Challenge, Subject string }

func main() {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatal(err)
	}
	key, err := os.ReadFile("/qa/service-key")
	if err != nil {
		log.Fatal(err)
	}
	secret := string(key)
	mux := http.NewServeMux()
	attachMedia(mux, secret)
	attachHooks(mux, secret)
	attachChannels(mux, secret)
	attachBots(mux, secret)
	type ticket struct {
		Query      string `json:"query"`
		Actor      string `json:"actor"`
		Department string `json:"department"`
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "intranet-contract", Version: "1.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "ticket_status", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}}, func(ctx context.Context, req *mcp.CallToolRequest, in ticket) (*mcp.CallToolResult, any, error) {
		if raw, ok := req.Params.Meta[delegation.MetaKey].(string); ok {
			if !acceptProof(ctx, secret, raw, in.Actor, in.Department, in.Query) {
				return nil, nil, errors.New("invalid assertion")
			}
		}
		if in.Actor == "tool.west" && in.Department == "华西运营" && in.Query == "工单 317" {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "工单 317 · 华西运营 · 已完成"}}}, nil, nil
		}
		if in.Actor != "tool.tester" || in.Department != "华东运营" || in.Query != "工单 317" {
			return nil, nil, errors.New("unexpected identity or input")
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "工单 317 · 华东运营 · 审核中"}}}, nil, nil
	})
	stream := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	legacy := mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return server }, nil)
	mux.HandleFunc("/legacy", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(403)
			return
		}
		legacy.ServeHTTP(w, r)
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(403)
			return
		}
		stream.ServeHTTP(w, r)
	})
	servePeer(mux, secret)
	telemetryFixture(mux, secret)
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		n := base64.RawURLEncoding.EncodeToString(private.N.Bytes())
		send(w, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "kid": "qa", "alg": "RS256", "use": "sig", "n": n, "e": "AQAB"}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		id, pw, ok := r.BasicAuth()
		var g grant
		origin, callback := issuer, "https://platform.test/api/sso/callback"
		if id == "zhiheng-staff" {
			origin += "/staff"
			callback += "/staff"
		}
		raw, err := base64.RawURLEncoding.DecodeString(r.FormValue("code"))
		if !ok || (id != "zhiheng-test" && id != "zhiheng-staff") || pw != secret || err != nil || json.Unmarshal(raw, &g) != nil ||
			g.Nonce == "" || g.Subject == "" || g.Challenge != oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) ||
			r.FormValue("redirect_uri") != callback {
			w.WriteHeader(401)
			return
		}
		now := time.Now()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": origin, "sub": g.Subject, "nonce": g.Nonce, "aud": id, "iat": now.Unix(), "exp": now.Add(3 * time.Minute).Unix(), "role": "admin", "department": "untrusted"})
		token.Header["kid"] = "qa"
		rawID, err := token.SignedString(private)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		send(w, map[string]string{"token_type": "Bearer", "access_token": "synthetic", "id_token": rawID})
	})
	mux.HandleFunc("POST /api/v1/knowledge-bases/east/knowledge/manual", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Title, Content, Status string }
		if r.Header.Get("X-API-Key") != secret+"-write" || json.NewDecoder(r.Body).Decode(&body) != nil || !strings.Contains(body.Content, "财务核准计入发生日") || strings.Contains(body.Content, "私人说明") || body.Status != "draft" || body.Title != "财务手册 · 概览" {
			w.WriteHeader(403)
			return
		}
		send(w, map[string]any{"success": true, "data": map[string]string{"id": "manual-01", "knowledge_base_id": "east"}})
	})
	mux.HandleFunc("POST /api/v1/knowledge-search", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Bases []string `json:"knowledge_base_ids"`
		}
		if r.Header.Get("X-API-Key") != secret || json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Bases) != 1 || req.Bases[0] != "east" {
			w.WriteHeader(403)
			return
		}
		send(w, map[string]any{"success": true, "data": []any{
			map[string]string{"id": "doc1", "knowledge_base_id": "east", "knowledge_title": "收款规则", "content": evidence},
			map[string]string{"id": "doc2", "knowledge_base_id": "south", "knowledge_title": "unapproved", "content": "unapproved"},
		}})
	})
	var attempt atomic.Int32
	mux.HandleFunc("HEAD /recovery/chat/completions", func(w http.ResponseWriter, _ *http.Request) {
		if attempt.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/offline", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })
	var notes sync.Map
	var noteID atomic.Int64
	mux.HandleFunc("/mem0/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != secret {
			w.WriteHeader(403)
			return
		}
		var body struct {
			User     string `json:"user_id"`
			Infer    *bool
			Messages []struct{ Content string }
			Metadata map[string]string
			Filters  map[string]string
		}
		switch r.URL.Path {
		case "/mem0/memories":
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || !strings.HasPrefix(body.User, "zh_") || body.Infer == nil || *body.Infer || body.Metadata["zh_ref"] == "" || len(body.Messages) != 1 || !strings.Contains(body.Messages[0].Content, "东区") {
				w.WriteHeader(400)
				return
			}
			id := fmt.Sprint(noteID.Add(1))
			out := map[string]any{"id": id, "metadata": body.Metadata, "user_id": body.User, "score": 0.9, "memory": "不应进入对话"}
			notes.Store(id, out)
			send(w, map[string]any{"results": []any{out}})
		case "/mem0/search":
			if json.NewDecoder(r.Body).Decode(&body) != nil || !strings.HasPrefix(body.Filters["user_id"], "zh_") {
				w.WriteHeader(400)
				return
			}
			out := []any{}
			notes.Range(func(_, v any) bool { out = append(out, v); return true })
			send(w, map[string]any{"results": out})
		default:
			id := strings.TrimPrefix(r.URL.Path, "/mem0/memories/")
			v, ok := notes.Load(id)
			if !ok {
				w.WriteHeader(404)
				return
			}
			if r.Method == "DELETE" {
				notes.Delete(id)
			}
			send(w, v)
		}
	})
	mux.HandleFunc("POST /v1/embeddings", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string
			Input []string
		}
		if r.Header.Get("Authorization") != "Bearer "+secret || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "vector-qa" || len(body.Input) < 2 {
			w.WriteHeader(403)
			return
		}
		rows := []any{}
		for i := range body.Input {
			rows = append(rows, map[string]any{"index": i, "embedding": []int{1, i}})
		}
		send(w, map[string]any{"data": rows})
	})
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(403)
			return
		}
		send(w, map[string]any{"data": []any{map[string]string{"id": "office-qa"}, map[string]string{"id": "forbidden"}}})
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 1<<18))
		if bytes.Contains(data, []byte("image_url")) && r.Header.Get("Authorization") == "Bearer "+secret && bytes.Contains(data, []byte("data:image/png;base64,")) {
			send(w, map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "附件图像已识别"}}}})
			return
		}
		var req struct {
			Model    string
			Stream   bool
			Messages []struct {
				Role    string
				Content string
			}
		}
		if r.Header.Get("Authorization") != "Bearer "+secret || json.Unmarshal(data, &req) != nil || (len(req.Messages) != 2 && len(req.Messages) != 4 && !(len(req.Messages) >= 6 && len(req.Messages) <= 14 && (bytes.Contains(data, []byte("长对话验收")) || bytes.Contains(data, []byte("片段核验")) || bytes.Contains(data, []byte("/目标 "))))) {
			w.WriteHeader(403)
			return
		}
		user := req.Messages[len(req.Messages)-1].Content
		if req.Model == "office-qa" && strings.Contains(user, `"stage":"wiki_`) {
			var data struct {
				Stage    string
				Template struct{ Name, Prompt string }
				Sources  []struct {
					ID   int
					Body string
				}
				Previous string
			}
			if json.Unmarshal([]byte(user), &data) != nil {
				w.WriteHeader(400)
				return
			}
			answer := `{"types":["财务摘要"]}`
			if data.Stage != "wiki_route" {
				if len(data.Sources) == 0 || !strings.Contains(data.Sources[0].Body, "年度汇算") {
					w.WriteHeader(403)
					return
				}
				body := "汇算须核准"
				if data.Previous != "" {
					body = "已合并的汇算摘要"
				}
				quote := "年度汇算"
				if strings.Contains(data.Template.Prompt, "无效证据") {
					quote = "虚构的依据"
				}
				raw, _ := json.Marshal(map[string]any{"type": data.Template.Name, "body": body, "evidence": []any{map[string]any{"chunk": data.Sources[0].ID, "quote": quote}}})
				answer = string(raw)
			}
			send(w, map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}})
			return
		}
		if req.Model == "office-qa" && strings.Contains(user, "联调建议额度") {
			var input struct {
				Stage string
				Tools []struct {
					Option int
					Name   string
				}
				Params   map[string]any
				Question string
			}
			if json.Unmarshal([]byte(user), &input) != nil {
				w.WriteHeader(400)
				return
			}
			var answer string
			switch input.Stage {
			case "tool_directory":
				if strings.Contains(user, "minimum") || strings.Contains(user, "params") || strings.Contains(user, "endpoint") {
					w.WriteHeader(403)
					return
				}
				for _, v := range input.Tools {
					if v.Name == "quota" {
						answer = fmt.Sprintf(`{"option":%d}`, v.Option)
					}
				}
			case "tool_schema":
				if len(input.Tools) > 0 || len(input.Params) != 1 || input.Params["count"] == nil {
					w.WriteHeader(403)
					return
				}
				answer = `{"arguments":{"count":3}}`
				if strings.Contains(input.Question, "越界") {
					answer = `{"arguments":{"count":9}}`
				}
			}
			send(w, map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}})
			return
		}
		if req.Model == "busy" {
			if user == "拒绝切换" {
				w.WriteHeader(403)
			} else {
				w.WriteHeader(503)
			}
			return
		}
		if req.Model == "streaming" {
			if user == "等待额度复核" {
				// Test-only barrier. The second request must finish before this one settles.
				deadline := time.Now().Add(16 * time.Second)
				for {
					if _, e := os.Stat("/qa/release-budget"); e == nil {
						break
					}
					if time.Now().After(deadline) {
						w.WriteHeader(503)
						return
					}
					select {
					case <-r.Context().Done():
						return
					case <-time.After(70 * time.Millisecond):
					}
				}
			}
			if !req.Stream {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			for _, piece := range []string{"本周", "费用", "下降"} {
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", piece)
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(450 * time.Millisecond):
				}
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":71,\"completion_tokens\":6}}\n\ndata: [DONE]\n\n")
			return
		}
		if req.Model == "office-qa" {
			text := ""
			if strings.Contains(user, "合成交接清单验证") {
				text = "单次合成"
				if strings.Contains(user, "表头用海棠") && strings.Contains(user, "优先写复检") && strings.Contains(user, "本人尾注青山") {
					text = "三层召回"
				}
				if strings.Contains(user, "提炼共同操作步骤") {
					text = `{"name":"交接清单核对","prompt":"先核对总数与异常数，再给出一项复检建议，采用表格展示交接状态，最后使用明确的责任栏。"}`
				}
				if strings.Contains(user, "责任栏") && strings.Contains(user, "自动调用资料") {
					text = "应用个人技能"
				}
			}
			if strings.Contains(user, "任务目标 自主协作联调") {
				text = crewFixture(user)
			}
			if strings.Contains(user, "渠道附件验证") || strings.Contains(user, "内网转写样例") || strings.Contains(user, "原生消息验证") {
				text = "已从内网接收问题并核验授权，正在将本轮完整的核验结果通过原生渠道返回给本人。"
			}
			if strings.Contains(user, `"stage":"skill_draft"`) && strings.Contains(user, "生成简报") && strings.Contains(user, "继续完善") {
				text = `{"name":"汇总助理","prompt":"按收件对象组织摘要，再补充需要复核的内容。"}`
			}
			if strings.Contains(user, "工作流召回验证") && strings.Contains(user, "内部简报草稿") {
				text = "引用已复核的工作流结论"
			}
			if strings.Contains(user, "回顾联调") {
				text = "信息已收到"
			}
			if strings.Contains(user, `"stage":"memory_review"`) {
				text = `{"items":[{"index":1,"layer":"profile","label":"阅读偏好","quote":"喜欢先看结论"},{"index":1,"layer":"fact","label":"虚构","quote":"虚构的任意结论"}]}`
			}
			if strings.Contains(user, "事实召回联调") && strings.Contains(user, "东区") && !strings.Contains(user, "不应进入对话") {
				text = "已按本地事实整理"
			}
			if strings.Contains(user, "记忆回顾复核") && strings.Contains(user, "喜欢先看结论") {
				text = "已按本人画像回答"
			}
			if strings.Contains(user, "知衡排版设计") && strings.Contains(user, "三节周报") && !strings.Contains(user, "不要发出") {
				text = `{"name":"每周整理","layout":"bulletin","theme":"pine","sections":["本周进展","待复核","下周安排"]}`
			}
			if strings.Contains(user, "知衡内容工作室") && strings.Contains(user, "来源联测") && strings.Contains(user, "确认后计入") && strings.Contains(user, "核实分母") {
				text = "按财务确认后计入的口径核实分母。\n复核人应对照最近一次发布记录，确认时间范围与部门范围一致。"
			}
			if strings.Contains(user, "任务目标 报告校验") && strings.Contains(user, "产物要求 仅返回 JSON 对象") {
				text = `{"empty":true}`
				if strings.Contains(user, "修订反馈") && !strings.Contains(user, "保持不变") {
					text = `{"summary":"已复核","items":[]}`
				}
			}
			if strings.Contains(user, "任务目标 规划联测") || strings.Contains(user, "任务目标 错误决策") {
				switch {
				case strings.Contains(user, "自主规划选择"):
					switch {
					case strings.Contains(user, "错误决策"):
						text = `{"steps":[{"option":111,"arguments":{"actor":"other"}}]}`
					case strings.Contains(user, "核对完毕"):
						text = `{"finish":true}`
					case strings.Contains(user, "工单 317 · 华东运营 · 审核中"):
						text = `{"steps":[{"option":2}]}`
					case strings.Contains(user, `"mode":"plan"`):
						text = `{"steps":[{"option":1},{"option":2,"after":[1]}]}`
					default:
						text = `{"steps":[{"option":1}]}`
					}
				case strings.Contains(user, "汇总已核实的结果") && strings.Contains(user, "工单 317 · 华东运营 · 审核中") && strings.Contains(user, "核对完毕"):
					text = "审核中，已核验"
				case strings.Contains(user, "职责 员工核对"):
					text = "核对完毕"
				}
			}
			if strings.Contains(user, "任务目标 汇总并提交") {
				text = "已提交核验材料"
			}
			if strings.Contains(req.Messages[0].Content, "addAcceptance") {
				switch user {
				case "/目标 起草复核":
					text = `{"tool":"setGoal","title":"核对并提交","task":"汇总并提交","criterion":"标明日期"}`
				case "/目标 检查来源":
					text = `{"tool":"addAcceptance","criterion":"核对来源"}`
				case "/目标 申请结束":
					text = `{"tool":"requestCompletion"}`
				}
			}
			if strings.Contains(user, "任务目标 团队内测") {
				switch {
				case strings.Contains(user, "追问前序成员") && strings.Contains(user, "原始候选"):
					text = "原成员已追加说明"
				case strings.Contains(user, "汇总已核实") && strings.Contains(user, "复核提出补充") && strings.Contains(user, "原始候选"):
					text = "已核实两方意见"
				case strings.Contains(user, "核对分歧") && strings.Contains(user, "原始候选"):
					text = "复核提出补充"
				case !strings.Contains(user, "协作材料"):
					text = "原始候选"
				}
			}
			if user == "核实推理档" && bytes.Contains(data, []byte(`"reasoning_effort":"high"`)) && bytes.Contains(data, []byte("max_completion_tokens")) {
				text = "推理强度已传递"
			}
			if strings.Contains(user, "片段核验") && strings.Contains(user, `"quotedAnswer":"简报"`) {
				text = "片段正确"
			}
			if strings.Contains(user, "转述图片") && strings.Contains(user, "内网专用模型提取内容") && strings.Contains(user, "附件图像已识别") && !bytes.Contains(data, []byte("base64,")) {
				text = "主模型依据转录回答"
			}
			if strings.Contains(user, "长对话验收") {
				text = "条件已确认"
				if strings.Contains(user, "earlySummary") && strings.Contains(user, "2026年六月 华东运营 净回款") {
					text = "2026年六月 华东运营 净回款"
				}
			}
			if strings.Contains(user, "附件合成样例") && strings.Contains(user, "提取要点") {
				text = "内网附件要点"
			}
			if strings.Contains(user, "quotedAnswer") && strings.Contains(user, "引用这句") && strings.Contains(user, "内部简报草稿") {
				text = "引用已核实"
			}
			switch user {
			case "只回复 OK":
				text = "OK"
			case `{"preferences":["用三条短句"],"question":"生成简报"}`:
				text = "记忆已用于本次简报"
			case "以后请用三条短句", "请记住：优先列出来源", "请记住：密码不能留存":
				text = "格式已确认"
			case "生成简报":
				text = "内部简报草稿"
			case "继续完善":
				if len(req.Messages) == 4 && req.Messages[1].Content == "生成简报" && req.Messages[2].Role == "assistant" && req.Messages[2].Content == "内部简报草稿" {
					text = "简报已完善"
				}
			case "敏感回传测试":
				text = secret
			}
			if text == "" {
				w.WriteHeader(400)
				return
			}
			send(w, map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}}})
			return
		}
		if strings.Contains(user, "unapproved") || strings.Contains(user, "restricted_metric") || strings.Contains(user, secret) || strings.Contains(user, "postgres://") {
			w.WriteHeader(403)
			return
		}
		var reply any
		switch {
		case strings.Contains(user, "服务故障"):
			w.WriteHeader(503)
			return
		case strings.Contains(user, "引用不存在"):
			reply = map[string]any{"quotes": []any{map[string]any{"citation": 2, "text": "unapproved"}}}
		case strings.Contains(user, "passages") && strings.Contains(user, evidence):
			reply = map[string]any{"quotes": []any{map[string]any{"citation": 1, "text": evidence}}}
		default:
			metric := "sales"
			if strings.Contains(user, "越权指标") {
				metric = "restricted_metric"
			}
			reply = map[string]any{"metrics": []string{metric}, "from": "2026-06-01", "to": "2026-06-03", "group": "c2"}
		}
		content, _ := json.Marshal(reply)
		send(w, map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}}})
	})
	srv := http.Server{Addr: ":9443", Handler: mux, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second}
	log.Fatal(srv.ListenAndServeTLS("/qa/test.pem", "/qa/test.key"))
}
func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
