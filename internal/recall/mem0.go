// Package recall is the optional secondary index for confirmed memories.
// The application owns the authoritative text, revisions and authorization.
package recall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"zhiheng/internal/netpolicy"
)

type Index interface {
	Save(context.Context, string, string, string) (string, error)
	Search(context.Context, string, string) ([]Match, error)
	Forget(context.Context, string, string, string) error
}
type Match struct {
	ID       string `json:"id"`
	Subject  string `json:"user_id"`
	Metadata struct {
		Tag string `json:"zh_ref"`
	} `json:"metadata"`
	Score float64 `json:"score"`
}
type results struct {
	Items []Match `json:"results"`
}
type mem0 struct {
	url string
	key string
}

func New(endpoint, key string) Index { return mem0{strings.TrimRight(endpoint, "/"), key} }

var validID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var denied = errors.New("private memory provider unavailable")
var missing = errors.New("memory not present")
var client = netpolicy.ServiceClient(6 * time.Second)

type obj = map[string]any

func (m mem0) call(ctx context.Context, method, path string, body any, dst any) error {
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return denied
		}
		reader = bytes.NewReader(b)
	}
	r, e := http.NewRequestWithContext(ctx, method, m.url+path, reader)
	if e != nil {
		return denied
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-API-Key", m.key)
	res, e := client.Do(r)
	if e != nil {
		return denied
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return missing
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return denied
	}
	if dst == nil {
		return nil
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 524289))
	if e != nil || len(raw) > 524288 || json.Unmarshal(raw, dst) != nil {
		return denied
	}
	return nil
}
func (m mem0) Save(ctx context.Context, subject, tag, text string) (string, error) {
	var out results
	body := obj{"user_id": subject, "infer": false, "messages": []obj{{"role": "user", "content": text}}, "metadata": obj{"zh_ref": tag}}
	if e := m.call(ctx, "POST", "/memories", body, &out); e != nil || len(out.Items) != 1 || !validID.MatchString(out.Items[0].ID) {
		return "", denied
	}
	return out.Items[0].ID, nil
}
func (m mem0) Search(ctx context.Context, subject, q string) ([]Match, error) {
	var out results
	e := m.call(ctx, "POST", "/search", obj{"filters": obj{"user_id": subject}, "query": q, "top_k": 10}, &out)
	if e != nil || len(out.Items) > 10 {
		return nil, denied
	}
	rows := []Match{}
	for _, x := range out.Items {
		if (x.Subject == "" || x.Subject == subject) && validID.MatchString(x.ID) && x.Metadata.Tag != "" {
			rows = append(rows, x)
		}
	}
	return rows, nil
}
func (m mem0) Forget(ctx context.Context, subject, tag, id string) error {
	if !validID.MatchString(id) {
		return denied
	}
	var out Match
	e := m.call(ctx, "GET", "/memories/"+id, nil, &out)
	if e == missing {
		return nil
	}
	if e != nil || out.ID != id || out.Metadata.Tag != tag || out.Subject != "" && out.Subject != subject {
		return denied
	}
	e = m.call(ctx, "DELETE", "/memories/"+id, nil, nil)
	if e == missing {
		return nil
	}
	return e
}
