package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

func telemetryFixture(mux *http.ServeMux, secret string) {
	type pair struct {
		Key   string `json:"key"`
		Value struct {
			S string `json:"stringValue"`
		} `json:"value"`
	}
	type span struct {
		Name       string `json:"name"`
		Trace      string `json:"traceId"`
		Span       string `json:"spanId"`
		Kind       int    `json:"kind"`
		Start      string `json:"startTimeUnixNano"`
		End        string `json:"endTimeUnixNano"`
		Attributes []pair `json:"attributes"`
		Status     struct {
			Code int `json:"code"`
		} `json:"status"`
	}
	mux.HandleFunc("POST /api/public/otel/v1/traces", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("langfuse-project-id") != "qa-only" || r.Header.Get("x-langfuse-ingestion-version") != "4" || r.Header.Get("Cookie") != "" {
			w.WriteHeader(401)
			return
		}
		var batch struct {
			ResourceSpans []struct {
				Resource struct {
					Attributes []pair `json:"attributes"`
				} `json:"resource"`
				ScopeSpans []struct {
					Scope struct {
						Name string `json:"name"`
					} `json:"scope"`
					Spans []span `json:"spans"`
				} `json:"scopeSpans"`
			} `json:"resourceSpans"`
		}
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&batch) != nil || len(batch.ResourceSpans) != 1 {
			w.WriteHeader(400)
			return
		}
		b := batch.ResourceSpans[0]
		if len(b.Resource.Attributes) != 1 || b.Resource.Attributes[0].Key != "service.name" || b.Resource.Attributes[0].Value.S != "zhiheng" || len(b.ScopeSpans) != 1 || b.ScopeSpans[0].Scope.Name != "zhiheng.agent" || len(b.ScopeSpans[0].Spans) == 0 {
			w.WriteHeader(400)
			return
		}
		for _, v := range b.ScopeSpans[0].Spans {
			start, e := strconv.ParseInt(v.Start, 10, 64)
			end, f := strconv.ParseInt(v.End, 10, 64)
			if e != nil || f != nil || end < start || v.Kind != 1 || v.Status.Code < 1 || v.Status.Code > 2 || !regexp.MustCompile("^[a-f0-9]{48}$").MatchString(v.Trace+v.Span) || len(v.Trace) != 32 || !regexp.MustCompile("^agent[.](chat|knowledge|data|tool|probe)$").MatchString(v.Name) || len(v.Attributes) != 2 || v.Attributes[0].Key != "zhiheng.outcome" || !strings.Contains("/succeeded/failed/denied/cancelled/rejected/expired/", "/"+v.Attributes[0].Value.S+"/") || v.Attributes[1].Key != "langfuse.trace.name" || v.Attributes[1].Value.S != v.Name {
				w.WriteHeader(400)
				return
			}
		}
		send(w, map[string]any{})
	})
}
