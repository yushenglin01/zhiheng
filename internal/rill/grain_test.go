package rill

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func TestGrainAndStaticLookupContract(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	issuer := "http://app:8081"
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/queries/metrics-views/zh_link/aggregation") {
			t.Error(r.URL.Path)
		}
		claims := jwt.MapClaims{}
		_, err := jwt.ParseWithClaims(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), claims, func(t *jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(issuer), jwt.WithAudience("http://"+r.Host), jwt.WithExpirationRequired())
		a, ok := claims["attr"].(map[string]any)
		if err != nil || !ok || claims["sys"] != nil || a["zh_dept"] != "D销售" {
			t.Error("wrong identity", err)
			return
		}
		var req obj
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req["limit"] != float64(10000) || !strings.Contains(core.JSON(req), "scope_dept") || !strings.Contains(core.JSON(req), "__zh_rows") {
			t.Error(req)
		}
		switch {
		case strings.Contains(r.URL.Path, "_43/"):
			if a["zh_fields"] != "|c2|c3|scope_dept|" || req["timeRange"] != nil || strings.Contains(core.JSON(req), "gross") || strings.Contains(core.JSON(req), "business_day") {
				t.Error(req, a)
			}
			fmt.Fprint(w, `{"data":[{"scope_dept":"D销售","c2":"X","c3":"一部","__zh_rows":1,"gross":27}]}`)
		case strings.Contains(r.URL.Path, "_44/"):
			fmt.Fprint(w, `{"data":[`+strings.Repeat("{},", 9999)+`{}]}`)
		case strings.Contains(r.URL.Path, "_45/"):
			fmt.Fprint(w, `{"data":[{"__zh_rows":1,"gross":"oops"}]}`)
		default:
			if a["zh_fields"] != "|c2|gross|scope_dept|" || req["where"] == nil || !strings.Contains(core.JSON(req), "2026-12-26T00:00:00Z") {
				t.Error(req, a)
			}
			fmt.Fprint(w, `{"data":[{"scope_dept":"D销售","business_day":"2026-12-25","c2":"X","__zh_rows":"2","gross":"12.40","hidden":12}]}`)
		}
	}))
	defer s.Close()
	client := New(config.Config{PrivateURL: issuer, RuntimeURL: s.URL, Key: "test"}, key)
	u := core.Actor{ID: 5, Revision: 2, Name: "成员", Role: "member", Login: "member", Active: true, Dept: "销售", Access: &core.Authorization{Check: func(v string) bool { return v == "bi:pivot:execute" }}, Filter: &core.RowFilter{Depts: []string{"销售"}, Fields: []string{"c2", "c3", "gross", "other"}}}
	ctx := context.Background()
	p := core.Plan{Source: 3, Metrics: []string{"gross"}, From: "2026-12-19", To: "2026-12-25", FilterBy: "c2", FilterValue: "X"}
	cols := []string{"c2"}
	if _, e := client.Lookup(ctx, 43, u, p, []string{"c2", "c3"}); e == nil {
		t.Fatal("filtered lookup")
	}
	for _, keys := range [][]string{{"c3"}, {"c2", "c2"}, {"c2", "scope_dept"}, {"c2", "c4"}} {
		if _, e := client.Grain(ctx, 42, u, p, keys); e == nil {
			t.Error(keys)
		}
	}
	limited := u
	limited.Access = nil
	if _, e = client.Grain(ctx, 42, limited, p, cols); e == nil || calls.Load() != 0 {
		t.Fatal("invalid request reached Rill")
	}
	rows, e := client.Grain(ctx, 42, u, p, cols)
	if e != nil || len(rows) != 1 || rows[0]["gross"] != json.Number("12.40") || rows[0]["hidden"] != nil || len(u.Filter.Fields) != 4 {
		t.Fatal(rows, e)
	}
	p.FilterBy, p.FilterValue = "", ""
	rows, e = client.Lookup(ctx, 43, u, p, []string{"c2", "c3"})
	if e != nil || len(rows) != 1 || rows[0]["gross"] != nil || rows[0]["c3"] != "一部" {
		t.Fatal(rows, e)
	}
	for _, version := range []int64{44, 45} {
		if _, e = client.Grain(ctx, version, u, p, cols); e == nil {
			t.Fatal("truncated or malformed data", version)
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}
