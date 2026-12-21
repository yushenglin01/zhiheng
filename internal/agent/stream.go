package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
	"zhiheng/internal/core"
)

type Usage struct {
	Input  *int64 `json:"prompt_tokens"`
	Output *int64 `json:"completion_tokens"`
}

func (m Remote) note(v Usage) {
	if m.Observe == nil {
		return
	}
	for _, n := range []*int64{v.Input, v.Output} {
		if n != nil && (*n < 0 || *n > 100000000) {
			return
		}
	}
	if v.Input != nil || v.Output != nil {
		m.Observe(v)
	}
}

// Only pre-response transport failures, throttling and transient upstream
// statuses permit a switch. Never retry invalid auth, content or partial text.
type unavailable struct{ error }

func (e unavailable) Unwrap() error { return e.error }
func Retryable(err error) bool {
	var e unavailable
	return errors.As(err, &e)
}
func post(ctx context.Context, client *http.Client, url, key, header string, payload any) (*http.Response, error) {
	return postHeaders(ctx, client, url, key, header, payload, nil)
}
func postHeaders(ctx context.Context, client *http.Client, url, key, header string, payload any, headers map[string]string) (*http.Response, error) {
	if client == nil {
		client = inner
	}
	req, e := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(core.JSON(payload)))
	if e != nil {
		return nil, core.Fail(503, "内网服务地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if key != "" {
		if header == "Authorization" {
			key = "Bearer " + key
		}
		req.Header.Set(header, key)
	}
	resp, e := client.Do(req)
	if e != nil {
		if errors.Is(e, context.DeadlineExceeded) {
			return nil, unavailable{core.Fail(504, "内网服务响应超时")}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, unavailable{core.Fail(503, "暂时无法连接内网服务")}
	}
	if resp.StatusCode == 200 {
		return resp, nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return nil, core.Fail(502, "内网服务拒绝请求，请联系管理员检查授权")
	case 429:
		return nil, unavailable{core.Fail(429, "内网服务请求繁忙，请稍后重试")}
	case 408, 500, 502, 503, 504:
		return nil, unavailable{core.Fail(502, "内网服务暂时不可用")}
	default:
		return nil, core.Fail(502, "内网服务拒绝了请求")
	}
}

type chatFrame struct {
	Usage   Usage           `json:"usage"`
	Error   json.RawMessage `json:"error"`
	Choices []struct {
		Index  int    `json:"index"`
		Finish string `json:"finish_reason"`
		Delta  struct {
			Content  string            `json:"content"`
			Calls    []json.RawMessage `json:"tool_calls"`
			Function *json.RawMessage  `json:"function_call"`
		} `json:"delta"`
	} `json:"choices"`
}

// Never publish a possible prefix of a credential split across frames.
func eligible(text, key string) (int, bool) {
	if key == "" {
		return len(text), true
	}
	if strings.Contains(text, key) {
		return 0, false
	}
	for i := min(len(key)-1, len(text)); i > 0; i-- {
		if strings.HasSuffix(text, key[:i]) {
			return len(text) - i, true
		}
	}
	return len(text), true
}

func (m Remote) readChat(ctx context.Context, body any, delta func(string) error) (ChatOutput, error) {
	res, e := post(ctx, m.Client, strings.TrimRight(m.URL, "/")+"/chat/completions", m.Key, "Authorization", body)
	if e != nil {
		return ChatOutput{}, e
	}
	defer res.Body.Close()
	if !strings.EqualFold(strings.TrimSpace(strings.SplitN(res.Header.Get("Content-Type"), ";", 2)[0]), "text/event-stream") {
		return ChatOutput{}, core.Fail(502, "服务未返回事件流，请确认内网模型的流式配置")
	}
	return m.parseStream(ctx, res.Body, delta)
}
func (m Remote) parseStream(ctx context.Context, body io.Reader, delta func(string) error) (ChatOutput, error) {
	invalid := core.Fail(502, "模型响应中断或格式无效，请重试")
	var empty ChatOutput
	scan := bufio.NewScanner(io.LimitReader(body, 2<<20))
	scan.Buffer(make([]byte, 8192), 128<<10)
	var text, frame strings.Builder
	var count, sent, frames int
	stop := false
	for scan.Scan() {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		line := scan.Text()
		if line != "" {
			if strings.HasPrefix(line, "data:") {
				if frame.Len() != 0 {
					frame.WriteByte('\n')
				}
				frame.WriteString(strings.TrimPrefix(line[5:], " "))
			}
			if frame.Len() > 128<<10 {
				return empty, invalid
			}
			continue
		}
		if frame.Len() == 0 {
			continue
		}
		raw := frame.String()
		frame.Reset()
		frames++
		if raw == "[DONE]" {
			if !stop || strings.TrimSpace(text.String()) == "" {
				return empty, invalid
			}
			return ChatOutput{Text: strings.TrimSpace(text.String())}, nil
		}
		var ev chatFrame
		if frames > 20000 || !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &ev) != nil || len(ev.Error) > 0 && string(ev.Error) != "null" || len(ev.Choices) > 1 {
			return empty, invalid
		}
		m.note(ev.Usage)
		if len(ev.Choices) == 0 {
			continue
		}
		part := ev.Choices[0]
		if stop || part.Index != 0 || len(part.Delta.Calls) > 0 || part.Delta.Function != nil || part.Finish != "" && part.Finish != "stop" {
			return empty, invalid
		}
		stop = part.Finish == "stop"
		v := part.Delta.Content
		if v == "" {
			continue
		}
		count += utf8.RuneCountInString(v)
		if count > 16000 || strings.ContainsRune(v, 0) {
			return empty, invalid
		}
		text.WriteString(v)
		rest := text.String()[sent:]
		edge, ok := eligible(rest, m.Key)
		if !ok {
			return empty, core.Fail(502, "模型回答含敏感内容")
		}
		if edge > 0 && delta != nil {
			if e := delta(rest[:edge]); e != nil {
				return empty, e
			}
		}
		sent += edge
	}
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	return empty, invalid
}
