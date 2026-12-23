package genmedia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/netpolicy"
)

type Input struct {
	Prompt, Voice, ID, Name string
	File                    []byte
}

var (
	Unclear     = errors.New("service did not confirm submission")
	Unavailable = errors.New("history temporarily unavailable")
	Failed      = errors.New("provider failed")
	handle      = regexp.MustCompile("^[A-Za-z0-9_-]{1,120}$")
	filename    = regexp.MustCompile("^[a-zA-Z0-9_\u4e00-\u9fff][a-zA-Z0-9_\u4e00-\u9fff. -]{0,180}$")
	mediaHTTP   = netpolicy.ServiceClient(100 * time.Second)
)

type endpoint config.MediaService

func (s endpoint) request(ctx context.Context, path, typ string, body io.Reader, limit int) ([]byte, error) {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	r, e := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.Endpoint, "/")+path, body)
	if e != nil {
		return nil, Invalid
	}
	if typ != "" {
		r.Header.Set("Content-Type", typ)
	}
	r.Header.Set("Authorization", "Bearer "+s.Key)
	res, e := mediaHTTP.Do(r)
	if e != nil {
		return nil, Unclear
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		if res.StatusCode >= 500 || res.StatusCode == 408 || res.StatusCode == 429 {
			return nil, Unclear
		}
		return nil, Failed
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if e != nil {
		return nil, Unclear
	}
	if len(data) > limit {
		return nil, Invalid
	}
	return data, nil
}
func (s endpoint) post(ctx context.Context, path string, v any) ([]byte, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return nil, Invalid
	}
	cap := 1 << 20
	if s.Protocol == "openai" {
		cap = 46 << 20
	}
	return s.request(ctx, path, "application/json", bytes.NewReader(b), cap)
}
func (s endpoint) form(ctx context.Context, path, key string, in Input) ([]byte, error) {
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	if form.WriteField("model", s.Model) != nil {
		return nil, Invalid
	}
	if in.Prompt != "" && form.WriteField("prompt", in.Prompt) != nil {
		return nil, Invalid
	}
	if s.Kind == "edit" && s.B64 && form.WriteField("response_format", "b64_json") != nil {
		return nil, Invalid
	}
	part, e := form.CreateFormFile(key, in.Name)
	if e != nil {
		return nil, Invalid
	}
	if _, e = part.Write(in.File); e != nil || form.Close() != nil {
		return nil, Invalid
	}
	return s.request(ctx, path, form.FormDataContentType(), &b, 46<<20)
}
func Submit(ctx context.Context, c config.MediaService, in Input) (Output, string, error) {
	s := endpoint(c)
	var b []byte
	var e error
	if s.Protocol == "comfyui" {
		// Copy the selected input, never mutate the published workflow shared by requests.
		var graph map[string]map[string]any
		data, err := json.Marshal(s.Graph)
		if err != nil || json.Unmarshal(data, &graph) != nil {
			return Output{}, "", Invalid
		}
		fields, ok := graph[s.InputNode]["inputs"].(map[string]any)
		if !ok {
			return Output{}, "", Invalid
		}
		fields[s.InputKey] = in.Prompt
		b, e = s.post(ctx, "/prompt", map[string]any{"prompt": graph, "client_id": in.ID})
		if e != nil {
			return Output{}, "", e
		}
		var info struct {
			ID string `json:"prompt_id"`
		}
		if json.Unmarshal(b, &info) != nil || !handle.MatchString(info.ID) {
			return Output{}, "", Unclear
		}
		return Output{}, info.ID, nil
	}
	switch s.Kind {
	case "image":
		req := map[string]any{"model": s.Model, "prompt": in.Prompt, "n": 1}
		if s.B64 {
			req["response_format"] = "b64_json"
		}
		b, e = s.post(ctx, "/images/generations", req)
	case "edit":
		b, e = s.form(ctx, "/images/edits", "image", in)
	case "tts":
		b, e = s.post(ctx, "/audio/speech", map[string]string{"model": s.Model, "voice": in.Voice, "input": in.Prompt, "response_format": "wav"})
	case "stt":
		b, e = s.form(ctx, "/audio/transcriptions", "file", in)
	default:
		return Output{}, "", Invalid
	}
	if e != nil {
		return Output{}, "", e
	}
	if s.Kind == "image" || s.Kind == "edit" {
		var response struct {
			Data []struct {
				B64 []byte `json:"b64_json"`
			}
		}
		if json.Unmarshal(b, &response) != nil || len(response.Data) != 1 {
			return Output{}, "", Invalid
		}
		b = response.Data[0].B64
	}
	if s.Kind == "stt" {
		var res struct{ Text string }
		if json.Unmarshal(b, &res) != nil {
			return Output{}, "", Invalid
		}
		b = []byte(res.Text)
	}
	out, e := Check(s.Kind, b)
	return out, "", e
}

type asset struct{ Filename, Subfolder, Type string }

func (v asset) valid() bool {
	if v.Type != "output" || !filename.MatchString(v.Filename) || strings.Contains(v.Filename, "..") || len(v.Subfolder) > 240 {
		return false
	}
	if v.Subfolder != "" {
		for _, part := range strings.Split(v.Subfolder, "/") {
			if !filename.MatchString(part) || strings.Contains(part, "..") {
				return false
			}
		}
	}
	return true
}

type record struct {
	Status struct {
		Completed bool
		Status    string `json:"status_str"`
	}
	Outputs map[string]map[string]json.RawMessage
}

func Poll(ctx context.Context, c config.MediaService, id string) (Output, error) {
	if !handle.MatchString(id) || c.Protocol != "comfyui" {
		return Output{}, Invalid
	}
	s := endpoint(c)
	b, e := s.request(ctx, "/history/"+id, "", nil, 4<<20)
	if e != nil {
		if errors.Is(e, Unclear) {
			e = Unavailable
		}
		return Output{}, e
	}
	var history map[string]record
	if json.Unmarshal(b, &history) != nil {
		return Output{}, Invalid
	}
	rec, ok := history[id]
	if !ok {
		return Output{}, Unavailable
	}
	if rec.Status.Status == "error" {
		return Output{}, Failed
	}
	if !rec.Status.Completed {
		return Output{}, Unavailable
	}
	var files []asset
	if json.Unmarshal(rec.Outputs[s.OutputNode][s.FilesKey], &files) != nil || len(files) != 1 || !files[0].valid() {
		return Output{}, Invalid
	}
	f := files[0]
	v := url.Values{"type": {"output"}, "filename": {f.Filename}, "subfolder": {f.Subfolder}}
	raw, e := s.request(ctx, "/view?"+v.Encode(), "", nil, Max)
	if errors.Is(e, Unclear) {
		return Output{}, Unavailable
	}
	if e != nil {
		return Output{}, e
	}
	return Check(s.Kind, raw)
}
