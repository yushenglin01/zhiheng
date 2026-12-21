package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
	"zhiheng/internal/config"
)

var errVector = errors.New("invalid private embedding response")

// Rerank receives only authorized local snippets and never changes their
// contents, document identifiers or revisions. Never accept provider-supplied
// text or URLs. Limit the disclosure and cost of a single lookup.
func Rerank(ctx context.Context, model config.Embedding, query string, hits []Hit) ([]Hit, error) {
	if model.Endpoint == "" || model.Name == "" || len(hits) == 0 || query == "" {
		return nil, errVector
	}
	count := min(len(hits), 16)
	input := []string{Clip(query, 700)}
	for _, h := range hits[:count] {
		input = append(input, Clip(h.Title+"\n"+h.Content, 1000))
	}
	body, e := json.Marshal(map[string]any{"model": model.Name, "input": input, "encoding_format": "float"})
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	r, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(model.Endpoint, "/")+"/embeddings", bytes.NewReader(body))
	if e != nil {
		return nil, errVector
	}
	r.Header.Set("Content-Type", "application/json")
	if model.Key != "" {
		r.Header.Set("Authorization", "Bearer "+model.Key)
	}
	resp, e := inner.Do(r)
	if e != nil {
		return nil, errVector
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errVector
	}
	raw, e := io.ReadAll(io.LimitReader(resp.Body, (3<<20)+1))
	if e != nil || len(raw) > 3<<20 {
		return nil, errVector
	}
	var payload struct {
		Data []struct {
			Index  *int      `json:"index"`
			Vector []float64 `json:"embedding"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &payload) != nil || len(payload.Data) != len(input) {
		return nil, errVector
	}
	dim := len(payload.Data[0].Vector)
	if dim < 1 || dim > 8192 {
		return nil, errVector
	}
	vectors := make([][]float64, len(input))
	for _, v := range payload.Data {
		if v.Index == nil || *v.Index < 0 || *v.Index >= len(input) || vectors[*v.Index] != nil || len(v.Vector) != dim {
			return nil, errVector
		}
		norm := 0.0
		for _, d := range v.Vector {
			norm += d * d
		}
		if norm < 1e-20 || math.IsNaN(norm) || math.IsInf(norm, 0) {
			return nil, errVector
		}
		scale := math.Sqrt(norm)
		for i := range v.Vector {
			v.Vector[i] /= scale
		}
		vectors[*v.Index] = v.Vector
	}
	type ranked struct {
		hit   Hit
		score float64
	}
	list := make([]ranked, count)
	for i, h := range hits[:count] {
		score := 0.0
		for j, v := range vectors[0] {
			score += v * vectors[i+1][j]
		}
		list[i] = ranked{h, score}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	out := append([]Hit(nil), hits...)
	for i, v := range list {
		out[i] = v.hit
	}
	return out, nil
}
