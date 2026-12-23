// Package telemetry exports a fixed, finite set of operational attributes.
// The exporter deliberately has no dependency on conversations or user models.
package telemetry

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/netpolicy"
)

type Observation struct {
	ID    int64
	Kind  string
	State string
	Start time.Time
	End   time.Time
}

var unavailable = errors.New("internal trace export failed")

type object = map[string]any

func attr(k, v string) object { return object{"key": k, "value": object{"stringValue": v}} }
func payload(key string, space int64, rows []Observation) ([]byte, error) {
	if len(rows) < 1 || len(rows) > 32 || key == "" {
		return nil, unavailable
	}
	spans := make([]object, 0, len(rows))
	for _, v := range rows {
		if !slices.Contains([]string{"chat", "tool", "knowledge", "data", "probe"}, v.Kind) || !slices.Contains([]string{"succeeded", "failed", "cancelled", "denied", "expired", "rejected"}, v.State) || v.Start.IsZero() || v.End.Before(v.Start) {
			return nil, unavailable
		}
		h := hmac.New(sha256.New, []byte(key))
		fmt.Fprintf(h, "zhiheng/otlp/%d/%d/%d", space, v.ID, v.End.UnixNano())
		ids := hex.EncodeToString(h.Sum(nil))
		code := 1
		if v.State != "succeeded" {
			code = 2
		}
		spans = append(spans, object{
			"traceId": ids[:32], "spanId": ids[32:48], "kind": 1, "name": "agent." + v.Kind,
			"startTimeUnixNano": strconv.FormatInt(v.Start.UnixNano(), 10), "endTimeUnixNano": strconv.FormatInt(v.End.UnixNano(), 10),
			"attributes": []object{attr("zhiheng.outcome", v.State), attr("langfuse.trace.name", "agent."+v.Kind)},
			"status":     object{"code": code},
		})
	}
	return json.Marshal(object{"resourceSpans": []object{{
		"resource":   object{"attributes": []object{attr("service.name", "zhiheng")}},
		"scopeSpans": []object{{"scope": object{"name": "zhiheng.agent"}, "spans": spans}},
	}}})
}
func Export(ctx context.Context, dest config.Langfuse, key string, space int64, rows []Observation) error {
	if dest.Endpoint == "" || dest.Validate() != nil {
		return unavailable
	}
	raw, e := payload(key, space, rows)
	if e != nil {
		return e
	}
	h := netpolicy.ServiceClient(5 * time.Second)
	defer h.CloseIdleConnections()
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(dest.Endpoint, "/")+"/api/public/otel/v1/traces", bytes.NewReader(raw))
	if e != nil {
		return unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+dest.SecretKey)
	req.Header.Set("langfuse-project-id", dest.ProjectID)
	req.Header.Set("x-langfuse-ingestion-version", "4")
	resp, e := h.Do(req)
	if e != nil {
		return unavailable
	}
	defer resp.Body.Close()
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != 200 || kind != "application/json" {
		return unavailable
	}
	reply, e := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if e != nil || len(reply) > 8192 || !accepted(reply) {
		return unavailable
	}
	return nil
}
func accepted(raw []byte) bool {
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return false
	}
	if len(v) == 0 {
		return true
	}
	data, ok := v["partialSuccess"]
	if !ok || len(v) != 1 {
		return false
	}
	var part map[string]json.RawMessage
	if json.Unmarshal(data, &part) != nil || part == nil {
		return false
	}
	n, ok := part["rejectedSpans"]
	return !ok || string(n) == `"0"` || string(n) == "0"
}
