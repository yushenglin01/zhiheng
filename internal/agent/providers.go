package agent

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type fields = map[string]any
type protocolRequest struct {
	url, auth string
	headers   map[string]string
	body      fields
}

func Limit(service config.ModelService, requested int, chat bool) int {
	if chat && service.Tune.MaxOutput > 0 {
		requested = service.Tune.MaxOutput
	}
	if service.OutputLimit > 0 {
		requested = min(requested, service.OutputLimit)
	}
	return requested
}

func (m Remote) settings() (string, map[string]string) {
	headers := map[string]string{}
	switch m.Service.Protocol {
	case "anthropic":
		headers["anthropic-version"] = "2023-06-01"
		return "x-api-key", headers
	case "gemini":
		return "x-goog-api-key", headers
	default:
		return "Authorization", headers
	}
}

func (m Remote) request(messages []message, maxTokens int, chat bool, files []Attachment) (protocolRequest, error) {
	api := m.Service.Protocol
	auth, headers := m.settings()
	req := protocolRequest{url: strings.TrimRight(m.URL, "/"), auth: auth, headers: headers}
	stream := chat && m.Stream
	if len(messages) < 2 || len(files) > 4 || !m.Service.Tune.ValidFor(m.Service) {
		return req, core.Bad("模型输入或生成参数不正确")
	}
	cost := 0
	for _, v := range messages {
		cost += len(v.Content) + 8
	}
	size := 0
	for _, v := range files {
		t, _, ok := strings.Cut(v.MIME, "/")
		if v.MIME == "application/pdf" {
			t = "pdf"
		}
		if !ok || !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "audio/wav", "audio/mpeg", "video/mp4", "application/pdf"}, v.MIME) || !slices.Contains(m.Service.Modalities, t) || len(v.Data) == 0 {
			return req, core.Bad("模型未获准处理该附件类型")
		}
		size += len(v.Data)
		cost += 1024 + len(v.Data)/64
	}
	if size > 12<<20 {
		return req, core.Bad("多媒体输入超限")
	}
	if cap := m.Service.ContextLimit; cap > 0 && cost+maxTokens > cap {
		return req, core.Bad("超过内网模型设置的上下文预算，请缩短对话或附件")
	}
	params := fields{}
	if !chat {
		params["temperature"] = 0.0
	} else {
		if t := m.Service.Tune.Temperature; t != nil {
			params["temperature"] = *t
		} else if api != "anthropic" {
			params["temperature"] = 0.2
		}
		if top := m.Service.Tune.TopP; top != nil {
			params["top_p"] = *top
		}
	}
	for i, s := range messages {
		if !utf8.ValidString(s.Content) || strings.ContainsRune(s.Content, 0) || i == 0 && s.Role != "system" {
			return req, core.Bad("模型消息无效")
		}
	}
	switch api {
	case "anthropic":
		req.url += "/messages"
		list := make([]fields, 0, len(messages)-1)
		for i, v := range messages[1:] {
			item := fields{"role": v.Role, "content": v.Content}
			if i == len(messages)-2 && len(files) > 0 {
				parts := []fields{{"type": "text", "text": v.Content}}
				for _, f := range files {
					typ := "image"
					if f.MIME == "application/pdf" {
						typ = "document"
					}
					parts = append(parts, fields{"type": typ, "source": fields{"type": "base64", "media_type": f.MIME, "data": f.Data}})
				}
				item["content"] = parts
			}
			list = append(list, item)
		}
		// Some deployments reject sampling controls entirely when using thinking.
		if !chat {
			delete(params, "temperature")
		}
		req.body = fields{"model": m.Model, "max_tokens": maxTokens, "messages": list, "system": messages[0].Content, "stream": stream}
	case "gemini":
		req.url += "/models/" + m.Model
		if stream {
			req.url += ":streamGenerateContent?alt=sse"
		} else {
			req.url += ":generateContent"
		}
		list := []fields{}
		for i, v := range messages[1:] {
			role := v.Role
			if role == "assistant" {
				role = "model"
			}
			parts := []fields{{"text": v.Content}}
			if i == len(messages)-2 {
				for _, f := range files {
					parts = append(parts, fields{"inlineData": fields{"mimeType": f.MIME, "data": f.Data}})
				}
			}
			list = append(list, fields{"role": role, "parts": parts})
		}
		params["maxOutputTokens"] = maxTokens
		if !chat {
			params["responseMimeType"] = "application/json"
		}
		if p, ok := params["top_p"]; ok {
			params["topP"] = p
			delete(params, "top_p")
		}
		req.body = fields{"generationConfig": params, "contents": list, "systemInstruction": fields{"parts": []fields{{"text": messages[0].Content}}}}
		return req, nil
	case "ollama":
		req.url += "/api/chat"
		list := []fields{}
		for _, v := range messages {
			list = append(list, fields{"role": v.Role, "content": v.Content})
		}
		if len(files) > 0 {
			images := [][]byte{}
			for _, f := range files {
				images = append(images, f.Data)
			}
			list[len(list)-1]["images"] = images
		}
		params["num_predict"] = maxTokens
		if m.Service.ContextLimit > 0 {
			params["num_ctx"] = m.Service.ContextLimit
		}
		req.body = fields{"model": m.Model, "messages": list, "stream": stream, "options": params}
		if !chat {
			req.body["format"] = "json"
		}
		return req, nil
	case "dashscope":
		req.url += "/services/aigc/text-generation/generation"
		params["result_format"] = "message"
		params["max_tokens"] = maxTokens
		params["enable_thinking"] = false
		if stream {
			headers["X-DashScope-SSE"] = "enable"
			params["incremental_output"] = true
		}
		req.body = fields{"model": m.Model, "input": fields{"messages": messages}, "parameters": params}
		return req, nil
	case "openai", "":
		req.url += "/chat/completions"
		req.body = fields{"model": m.Model, "messages": messages, "max_tokens": maxTokens}
		if effort := m.Service.Effort; effort != "" {
			if !chat || !m.Service.Reasoning || !slices.Contains([]string{"low", "medium", "high"}, effort) {
				return req, core.Bad("推理强度未获当前服务支持")
			}
			delete(req.body, "max_tokens")
			delete(params, "temperature")
			delete(params, "top_p")
			req.body["max_completion_tokens"] = maxTokens
			req.body["reasoning_effort"] = effort
		}
		if len(files) > 0 {
			list := []fields{}
			for _, v := range messages {
				list = append(list, fields{"role": v.Role, "content": v.Content})
			}
			last := list[len(list)-1]
			parts := []fields{{"type": "text", "text": last["content"]}}
			for _, f := range files {
				if strings.HasPrefix(f.MIME, "audio/") {
					format := "wav"
					if f.MIME == "audio/mpeg" {
						format = "mp3"
					}
					parts = append(parts, fields{"type": "input_audio", "input_audio": fields{"data": f.Data, "format": format}})
				} else {
					parts = append(parts, fields{"type": "image_url", "image_url": fields{"url": "data:" + f.MIME + ";base64," + base64.StdEncoding.EncodeToString(f.Data)}})
				}
			}
			last["content"] = parts
			req.body["messages"] = list
		}
		if stream {
			req.body["stream"] = true
			req.body["stream_options"] = map[string]bool{"include_usage": true}
		}
	default:
		return req, core.Bad("不支持的模型协议")
	}
	for k, v := range params {
		req.body[k] = v
	}
	return req, nil
}

var badResponse = core.Fail(502, "模型响应不完整或含未授权的动作")

func (m Remote) generate(ctx context.Context, msgs []message, ceiling int, chat bool, files []Attachment, delta func(string) error) (ChatOutput, error) {
	var empty ChatOutput
	req, e := m.request(msgs, Limit(m.Service, ceiling, chat), chat, files)
	if e != nil {
		return empty, e
	}
	stream := m.Stream && chat
	if stream && (m.Service.Protocol == "" || m.Service.Protocol == "openai") {
		return m.readChat(ctx, req.body, delta)
	}
	resp, e := postHeaders(ctx, m.Client, req.url, m.Key, req.auth, req.body, req.headers)
	if e != nil {
		return empty, e
	}
	defer resp.Body.Close()
	acc := &modelReply{remote: m}
	if stream {
		mime := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
		if m.Service.Protocol == "ollama" {
			if mime != "application/x-ndjson" && mime != "application/json" {
				return empty, badResponse
			}
		} else if mime != "text/event-stream" {
			return empty, badResponse
		}
		acc.delta = delta
		if e = acc.read(ctx, resp.Body); e != nil {
			return empty, e
		}
	} else {
		b, e := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
		if e != nil || len(b) > 2<<20 {
			return empty, badResponse
		}
		if err := acc.parse(b, false); err != nil {
			return empty, err
		}
	}
	result := strings.TrimSpace(acc.text.String())
	if !acc.done || result == "" || m.Key != "" && strings.Contains(result, m.Key) {
		return empty, badResponse
	}
	return ChatOutput{Text: result}, nil
}

type modelReply struct {
	remote              Remote
	text                strings.Builder
	sent, chars         int
	started, stop, done bool
	delta               func(string) error
	usage               Usage
}

func (x *modelReply) add(s string) error {
	x.chars += utf8.RuneCountInString(s)
	if x.chars > 16000 || strings.ContainsRune(s, 0) {
		return badResponse
	}
	x.text.WriteString(s)
	rest := x.text.String()[x.sent:]
	n, ok := eligible(rest, x.remote.Key)
	if !ok {
		return badResponse
	}
	if x.delta != nil && n > 0 {
		if err := x.delta(rest[:n]); err != nil {
			return err
		}
	}
	x.sent += n
	return nil
}
func (x *modelReply) count(input, output *int64) {
	if input != nil {
		x.usage.Input = input
	}
	if output != nil {
		x.usage.Output = output
	}
	x.remote.note(x.usage)
}
func (x *modelReply) read(ctx context.Context, body io.Reader) error {
	ndjson := x.remote.Service.Protocol == "ollama"
	limited := &io.LimitedReader{R: body, N: (2 << 20) + 1}
	scan := bufio.NewScanner(limited)
	scan.Buffer(make([]byte, 8192), 128<<10)
	var buf strings.Builder
	events := 0
	flush := func() error {
		if buf.Len() == 0 {
			return nil
		}
		raw := buf.String()
		buf.Reset()
		events++
		if events > 20000 {
			return badResponse
		}
		if raw == "[DONE]" && x.done {
			return nil
		}
		return x.parse([]byte(raw), true)
	}
	for scan.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := scan.Text()
		if ndjson {
			buf.WriteString(line)
		}
		if ndjson || line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			if buf.Len() > 0 {
				buf.WriteByte('\n')
			}
			buf.WriteString(strings.TrimPrefix(line[5:], " "))
			if buf.Len() > 128<<10 {
				return badResponse
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if limited.N == 0 || scan.Err() != nil || buf.Len() != 0 || !x.done {
		return badResponse
	}
	return nil
}

type providerPart struct {
	Type    string
	Text    string
	Thought bool
	Call    json.RawMessage `json:"functionCall"`
}
type providerMessage struct {
	Content  string
	Calls    []json.RawMessage `json:"tool_calls"`
	Function *json.RawMessage  `json:"function_call"`
}
type providerChoice struct {
	Finish  string `json:"finish_reason"`
	Message providerMessage
}

func (x *modelReply) parse(b []byte, stream bool) error {
	if !utf8.Valid(b) || !json.Valid(b) {
		return badResponse
	}
	var common struct {
		Error json.RawMessage
		Code  string
	}
	if json.Unmarshal(b, &common) != nil || len(common.Error) > 0 && string(common.Error) != "null" || common.Code != "" {
		return badResponse
	}
	if x.done {
		return badResponse
	}
	switch x.remote.Service.Protocol {
	case "anthropic":
		type counts struct {
			In  *int64 `json:"input_tokens"`
			Out *int64 `json:"output_tokens"`
		}
		var z struct {
			Type    string
			Usage   counts
			Content []providerPart
			Stop    string `json:"stop_reason"`
			Message struct{ Usage counts }
			Block   providerPart `json:"content_block"`
			Delta   struct {
				Type, Text string
				Stop       string `json:"stop_reason"`
			}
		}
		if json.Unmarshal(b, &z) != nil {
			return badResponse
		}
		x.count(z.Usage.In, z.Usage.Out)
		if !stream {
			if z.Stop != "end_turn" && z.Stop != "stop_sequence" {
				return badResponse
			}
			for _, part := range z.Content {
				if part.Type == "thinking" || part.Type == "redacted_thinking" {
					continue
				}
				if part.Type != "text" {
					return badResponse
				}
				if e := x.add(part.Text); e != nil {
					return e
				}
			}
			x.done = true
			return nil
		}
		switch z.Type {
		case "ping":
			return nil
		case "message_start":
			if x.started {
				return badResponse
			}
			x.started = true
			x.count(z.Message.Usage.In, z.Message.Usage.Out)
		case "content_block_start":
			if !x.started || x.stop || !slices.Contains([]string{"text", "thinking", "redacted_thinking"}, z.Block.Type) {
				return badResponse
			}
			if z.Block.Type == "text" {
				return x.add(z.Block.Text)
			}
		case "content_block_delta":
			if !x.started || x.stop {
				return badResponse
			}
			switch z.Delta.Type {
			case "text_delta":
				return x.add(z.Delta.Text)
			case "thinking_delta", "signature_delta", "citations_delta":
				return nil
			default:
				return badResponse
			}
		case "content_block_stop":
			if !x.started || x.stop {
				return badResponse
			}
		case "message_delta":
			if !x.started || x.stop || z.Delta.Stop != "end_turn" && z.Delta.Stop != "stop_sequence" {
				return badResponse
			}
			x.stop = true
		case "message_stop":
			if !x.stop {
				return badResponse
			}
			x.done = true
		default:
			return badResponse
		}
		return nil
	case "gemini":
		var z struct {
			Candidates []struct {
				Content struct{ Parts []providerPart }
				Finish  string `json:"finishReason"`
			}
			Meta struct {
				Input    *int64 `json:"promptTokenCount"`
				Output   *int64 `json:"candidatesTokenCount"`
				Thinking *int64 `json:"thoughtsTokenCount"`
			} `json:"usageMetadata"`
		}
		if json.Unmarshal(b, &z) != nil || len(z.Candidates) != 1 {
			return badResponse
		}
		if z.Meta.Output != nil && z.Meta.Thinking != nil {
			if *z.Meta.Thinking < 0 || *z.Meta.Thinking > 100000000 {
				return badResponse
			}
			*z.Meta.Output += *z.Meta.Thinking
		}
		x.count(z.Meta.Input, z.Meta.Output)
		c := z.Candidates[0]
		if c.Finish != "STOP" && (c.Finish != "" || !stream) {
			return badResponse
		}
		for _, p := range c.Content.Parts {
			if len(p.Call) > 0 {
				return badResponse
			}
			if !p.Thought {
				if err := x.add(p.Text); err != nil {
					return err
				}
			}
		}
		x.done = c.Finish == "STOP"
		return nil
	case "ollama":
		var z struct {
			Message providerMessage
			Done    bool
			Reason  string `json:"done_reason"`
			In      *int64 `json:"prompt_eval_count"`
			Out     *int64 `json:"eval_count"`
		}
		if json.Unmarshal(b, &z) != nil || len(z.Message.Calls) > 0 || z.Reason != "" && z.Reason != "stop" {
			return badResponse
		}
		x.count(z.In, z.Out)
		x.done = z.Done
		return x.add(z.Message.Content)
	case "dashscope":
		var z struct {
			Output struct{ Choices []providerChoice }
			Usage  struct {
				In  *int64 `json:"input_tokens"`
				Out *int64 `json:"output_tokens"`
			}
		}
		if json.Unmarshal(b, &z) != nil || len(z.Output.Choices) != 1 {
			return badResponse
		}
		c := z.Output.Choices[0]
		if len(c.Message.Calls) != 0 || c.Message.Function != nil || c.Finish != "stop" && (!stream || c.Finish != "" && c.Finish != "null") {
			return badResponse
		}
		x.count(z.Usage.In, z.Usage.Out)
		x.done = c.Finish == "stop"
		return x.add(c.Message.Content)
	default:
		var z struct {
			Usage   Usage
			Choices []providerChoice
		}
		if json.Unmarshal(b, &z) != nil || len(z.Choices) != 1 {
			return badResponse
		}
		x.count(z.Usage.Input, z.Usage.Output)
		c := z.Choices[0]
		if len(c.Message.Calls) != 0 || c.Message.Function != nil || c.Finish != "" && c.Finish != "stop" {
			return badResponse
		}
		x.done = true
		return x.add(c.Message.Content)
	}
}

// Discovery is read-only. Only names already approved by an operator can
// become selectable, including on a registry with untrusted extra entries.
func Discover(ctx context.Context, p config.ModelService) ([]string, error) {
	if !p.Discover {
		return nil, core.Denied
	}
	endpoint := strings.TrimRight(p.Endpoint, "/") + "/models"
	if p.Protocol == "ollama" {
		endpoint = strings.TrimRight(p.Endpoint, "/") + "/api/tags"
	}
	header, extra := (Remote{Service: p}).settings()
	if header == "Authorization" && p.Key != "" {
		p.Key = "Bearer " + p.Key
	}
	req, e := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if e != nil {
		return nil, core.Bad("模型目录地址无效")
	}
	if p.Key != "" {
		req.Header.Set(header, p.Key)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, e := inner.Do(req)
	if e != nil {
		return nil, core.Fail(502, "内网模型目录不可用")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, core.Fail(502, fmt.Sprintf("内网目录返回状态 %d", resp.StatusCode))
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	type entry struct{ ID, Name, Model string }
	var data struct {
		Data   []entry
		Models []entry
		Output struct{ Models []entry }
	}
	if e != nil || len(b) > 1<<20 || json.Unmarshal(b, &data) != nil {
		return nil, badResponse
	}
	result := []string{}
	for _, v := range append(append(data.Data, data.Models...), data.Output.Models...) {
		name := v.ID
		if name == "" {
			name = v.Name
		}
		if name == "" {
			name = v.Model
		}
		if p.Protocol == "gemini" {
			name = strings.TrimPrefix(name, "models/")
		}
		if (name == p.Name || slices.Contains(p.AllowedModels, name)) && !slices.Contains(result, name) {
			result = append(result, name)
		}
	}
	sort.Strings(result)
	return result, nil
}
