package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
	"zhiheng/sdk/relay"
)

var channelHTTP = netpolicy.ServiceClient(18 * time.Second)
var resource = regexp.MustCompile("^[a-zA-Z0-9_@.-]{1,196}$")

func (n *Native) request(ctx context.Context, method, path, mime string, body io.Reader, auth bool, limit int64) ([]byte, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return nil, protocolError
	}
	req, e := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(n.c.Endpoint, "/")+path, body)
	if e != nil {
		return nil, protocolError
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	if auth {
		key, e := n.access(ctx)
		if e != nil {
			return nil, e
		}
		if n.c.Network == "feishu" {
			req.Header.Set("Authorization", "Bearer "+key)
		} else {
			req.Header.Set("x-acs-dingtalk-access-token", key)
		}
	}
	res, e := channelHTTP.Do(req)
	if e != nil {
		return nil, protocolError
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && res.StatusCode != 201 {
		if res.StatusCode == 401 && auth {
			n.auth.Lock()
			n.expiry = time.Time{}
			n.auth.Unlock()
		}
		return nil, protocolError
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || int64(len(raw)) > limit || len(raw) == 0 {
		return nil, protocolError
	}
	return raw, nil
}
func (n *Native) post(ctx context.Context, path string, input, output any) error {
	raw, e := n.request(ctx, "POST", path, "application/json", strings.NewReader(core.JSON(input)), false, 128<<10)
	if e != nil || json.Unmarshal(raw, output) != nil {
		return protocolError
	}
	return nil
}
func (n *Native) access(ctx context.Context) (string, error) {
	n.auth.Lock()
	defer n.auth.Unlock()
	if time.Now().Before(n.expiry) {
		return n.token, nil
	}
	c := n.c
	var value string
	var seconds int
	switch c.Network {
	case "feishu":
		var v struct {
			Code   *int
			Token  string `json:"tenant_access_token"`
			Expire int
		}
		if n.post(ctx, "/open-apis/auth/v3/tenant_access_token/internal", obj{"app_id": c.AppID, "app_secret": c.Native.Secret}, &v) != nil || v.Code == nil || *v.Code != 0 {
			return "", protocolError
		}
		seconds = v.Expire
		value = v.Token
	case "dingtalk":
		var v struct {
			AccessToken string
			ExpireIn    int
		}
		if n.post(ctx, "/v1.0/oauth2/accessToken", obj{"appKey": c.AppID, "appSecret": c.Native.Secret}, &v) != nil {
			return "", protocolError
		}
		seconds = v.ExpireIn
		value = v.AccessToken
	}
	if seconds < 1 || !core.Text(value, 4096) {
		return "", protocolError
	}
	n.token = value
	n.expiry = time.Now().Add(time.Duration(max(0, min(3600, seconds)-60)) * time.Second)
	return value, nil
}
func (n *Native) feishu(ctx context.Context, method, path string, body, out any) error {
	if n.c.Network != "feishu" {
		return protocolError
	}
	var r io.Reader
	if body != nil {
		r = strings.NewReader(core.JSON(body))
	}
	raw, e := n.request(ctx, method, "/open-apis/"+path, "application/json", r, true, 2<<20)
	if e != nil {
		return e
	}
	return feishuBody(raw, out)
}
func feishuBody(raw []byte, out any) error {
	var v struct {
		Code *int
		Data json.RawMessage
	}
	if json.Unmarshal(raw, &v) != nil || v.Code == nil || *v.Code != 0 {
		return protocolError
	}
	if out != nil && (len(v.Data) == 0 || string(v.Data) == "null" || json.Unmarshal(v.Data, out) != nil) {
		return protocolError
	}
	return nil
}
func (n *Native) message(ctx context.Context, to, kind, uuid string, content obj) (string, error) {
	if !account.MatchString(to) {
		return "", protocolError
	}
	data := obj{"receive_id": to, "msg_type": kind, "content": core.JSON(content), "uuid": uuid}
	var res struct {
		ID string `json:"message_id"`
	}
	if e := n.feishu(ctx, "POST", "im/v1/messages?receive_id_type=open_id", data, &res); e != nil || !resource.MatchString(res.ID) {
		return "", protocolError
	}
	return res.ID, nil
}
func (n *Native) Deliver(ctx context.Context, data []byte, id string) error {
	var p relay.Reply
	if json.Unmarshal(data, &p) != nil || p.Network != n.c.Network || p.AppID != n.c.AppID || !account.MatchString(p.Recipient) {
		return protocolError
	}
	switch n.c.Network {
	case "wecom":
		return n.wecomSend(ctx, p.Body)
	case "dingtalk":
		raw, e := n.request(ctx, "POST", "/v1.0/robot/oToMessages/batchSend", "application/json", bytes.NewReader(p.Body), true, 32768)
		var v struct {
			ProcessQueryKey           string
			InvalidStaffIdList        []string
			FlowControlledStaffIdList []string
		}
		if e != nil || json.Unmarshal(raw, &v) != nil || v.ProcessQueryKey == "" || len(v.InvalidStaffIdList) > 0 || len(v.FlowControlledStaffIdList) > 0 {
			return protocolError
		}
		return nil
	case "feishu":
		var payload struct{ Content string }
		var content obj
		if json.Unmarshal(p.Body, &payload) != nil || json.Unmarshal([]byte(payload.Content), &content) != nil {
			return protocolError
		}
		_, e := n.message(ctx, p.Recipient, "text", id, content)
		return e
	}
	return protocolError
}
func (n *Native) Progress(ctx context.Context, to, id, existing, stage, body string) (string, error) {
	card := obj{"config": obj{"update_multi": true}, "header": obj{"title": obj{"tag": "plain_text", "content": stage}, "template": "blue"}, "elements": []obj{{"tag": "div", "text": obj{"tag": "plain_text", "content": plain.Replace(body)}}}}
	if existing == "" {
		return n.message(ctx, to, "interactive", id, card)
	}
	if !resource.MatchString(existing) || strings.Contains(existing, "..") {
		return "", protocolError
	}
	return existing, n.feishu(ctx, "PATCH", "im/v1/messages/"+url.PathEscape(existing), obj{"content": core.JSON(card)}, nil)
}
func (n *Native) Resource(ctx context.Context, m Message) ([]byte, error) {
	if n.c.Network != "feishu" || m.File == nil || !n.c.Native.Media || !resource.MatchString(m.ID) || !resource.MatchString(m.File.Key) || strings.Contains(m.ID+m.File.Key, "..") {
		return nil, protocolError
	}
	kind := "file"
	if m.File.Kind == "image" {
		kind = "image"
	}
	return n.request(ctx, "GET", "/open-apis/im/v1/messages/"+m.ID+"/resources/"+m.File.Key+"?type="+kind, "", nil, true, 3<<20)
}
func (n *Native) SendFile(ctx context.Context, to, id, name string, body []byte) error {
	if n.c.Network != "feishu" || !n.c.Native.Media || !core.Text(name, 128) || strings.ContainsAny(name, "\"/\\") || len(body) > 12<<20 {
		return protocolError
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	kind, typ := "file", "stream"
	if strings.HasSuffix(name, ".opus") {
		kind, typ = "audio", "opus"
	}
	if w.WriteField("file_type", typ) != nil || w.WriteField("file_name", name) != nil {
		return protocolError
	}
	f, e := w.CreateFormFile("file", name)
	if e != nil {
		return e
	}
	if _, e = f.Write(body); e != nil || w.Close() != nil {
		return protocolError
	}
	raw, e := n.request(ctx, "POST", "/open-apis/im/v1/files", w.FormDataContentType(), &buf, true, 65536)
	var result struct {
		Key string `json:"file_key"`
	}
	if e != nil || feishuBody(raw, &result) != nil || !resource.MatchString(result.Key) {
		return protocolError
	}
	_, e = n.message(ctx, to, kind, id, obj{"file_key": result.Key})
	return e
}

type Time struct {
	Timestamp string `json:"timestamp,omitempty"`
	Date      string `json:"date,omitempty"`
	Zone      string `json:"timezone,omitempty"`
}
type Event struct {
	Summary string `json:"summary"`
	Start   Time   `json:"start_time"`
	End     Time   `json:"end_time"`
}
type Calendar struct {
	Items []Event `json:"items"`
	More  bool    `json:"has_more"`
}

func (n *Native) Calendar(ctx context.Context, name string, from, to time.Time) (Calendar, error) {
	var out Calendar
	id := n.c.Native.Calendars[name]
	if id == "" || !from.Before(to) || to.Sub(from) > 31*24*time.Hour {
		return out, core.Bad("请在已授权的日历中选择 31 天内的日期")
	}
	e := n.feishu(ctx, "GET", fmt.Sprintf("calendar/v4/calendars/%s/events?start_time=%d&end_time=%d&page_size=100", url.PathEscape(id), from.Unix(), to.Unix()), nil, &out)
	return out, e
}

type Doc struct {
	Title   string `json:"title"`
	Rev     int64  `json:"revision_id"`
	Content string `json:"content"`
}

func (n *Native) Document(ctx context.Context, name string, read bool) (Doc, error) {
	var out struct {
		Document Doc `json:"document"`
	}
	id := n.c.Native.Documents[name]
	if id == "" {
		return Doc{}, core.Denied
	}
	path := "docx/v1/documents/" + url.PathEscape(id)
	e := n.feishu(ctx, "GET", path, nil, &out)
	if e != nil || out.Document.Rev < 1 {
		return Doc{}, protocolError
	}
	if read {
		var v struct {
			Content string `json:"content"`
		}
		if e = n.feishu(ctx, "GET", path+"/raw_content", nil, &v); e != nil {
			return Doc{}, e
		}
		out.Document.Content = v.Content
		rev, e := n.Document(ctx, name, false)
		if e != nil || rev.Rev != out.Document.Rev {
			return Doc{}, core.Conflict
		}
	}
	return out.Document, nil
}
func (n *Native) Append(ctx context.Context, name, content, uuid string, revision int64) error {
	id := n.c.Native.Documents[name]
	if id == "" || revision <= 0 || strings.TrimSpace(content) == "" {
		return core.Denied
	}
	allowed := false
	for _, alias := range n.c.Native.Writable {
		if alias == name {
			allowed = true
		}
	}
	if !allowed {
		return core.Denied
	}
	v, e := n.Document(ctx, name, false)
	if e != nil {
		return e
	}
	if v.Rev != revision {
		return core.Conflict
	}
	path := fmt.Sprintf("docx/v1/documents/%s/blocks/%s/children?document_revision_id=%d&client_token=%s", url.PathEscape(id), url.PathEscape(id), revision, url.QueryEscape(uuid))
	payload := obj{"index": -1, "children": []obj{{"block_type": 2, "text": obj{"elements": []obj{{"text_run": obj{"content": content}}}}}}}
	var res struct {
		Children []json.RawMessage `json:"children"`
	}
	if e = n.feishu(ctx, "POST", path, payload, &res); e != nil || len(res.Children) != 1 {
		return protocolError
	}
	return nil
}
