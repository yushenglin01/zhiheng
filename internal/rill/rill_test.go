package rill

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"gopkg.in/yaml.v3"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func catalog() (core.Spec, []core.Column) {
	cols := []core.Column{{Key: "c0", Name: "日期", Type: "date"}, {Key: "c1", Name: "部门", Type: "text"}, {Key: "c2", Name: "渠道", Type: "text"}, {Key: "c3", Name: "金额", Type: "number"}, {Key: "c4", Name: "退款", Type: "number"}}
	spec := core.Spec{Date: "c0", Dept: "c1", Dimensions: []core.Dimension{{Key: "c1", Name: "部门", Level: "admin"}, {Key: "c2", Name: "渠道", Level: "member"}},
		Metrics: []core.Metric{{Key: "gross", Name: "收入", Field: "c3", Level: "member", Agg: "sum"}, {Key: "pct", Name: "占比", Field: "c4", Denom: "c3", Unit: "%", Level: "manager", Agg: "ratio"}}}
	return spec, cols
}
func TestCompiler(t *testing.T) {
	spec, cols := catalog()
	path := "http://app:8081/data/42/proof.csv"
	files, e := Compile(spec, cols, path)
	if e != nil || len(files) != 7 {
		t.Fatal(e, files)
	}
	for k, b := range files {
		var m obj
		if e := yaml.Unmarshal(b, &m); e != nil {
			t.Fatal(k, e)
		}
	}
	view := string(files["metrics/zh_view.yaml"])
	for _, q := range []string{"row_filter", "as_sql_string .user.zh_dept", "scope_dept", "exclude", "manager", "100.0 * sum(n_c4) / nullif(sum(n_c3),0)"} {
		if !strings.Contains(view, q) {
			t.Error(q)
		}
	}
	if !strings.Contains(string(files["models/zh_fact.yaml"]), "DECIMAL(28,8)") || !strings.Contains(string(files["models/zh_input.yaml"]), path) {
		t.Fatal("invalid models")
	}
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		folder, e := materialize(dir, "zh_42", files)
		if e != nil {
			t.Fatal(e)
		}
		for k, b := range files {
			data, e := os.ReadFile(filepath.Join(folder, k))
			if e != nil || string(data) != string(b) {
				t.Fatal(k, e)
			}
		}
	}
	spec.Metrics[0].Field = "invalid"
	if _, e = Compile(spec, cols, path); e == nil {
		t.Fatal("unknown field accepted")
	}
}
func TestRillContract(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	issuer := "http://app:8081"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/instances/zh_v3_42/queries/metrics-views/zh_view/aggregation" {
			t.Error(r.Method, r.URL.Path)
		}
		claims := jwt.MapClaims{}
		_, err := jwt.ParseWithClaims(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), claims, func(t *jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(issuer), jwt.WithAudience("http://"+r.Host), jwt.WithExpirationRequired())
		if err != nil || claims["sys"] != nil || claims["sub"] != "user-7-v9" {
			t.Error("unexpected identity", err)
		}
		if a, ok := claims["attr"].(map[string]any); !ok || a["zh_role"] != "member" || a["zh_dept"] != "D销售" {
			t.Error("missing scope")
		}
		var req obj
		if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
			t.Error(e)
		}
		if req["limit"] != float64(501) || req["where"] == nil || !strings.Contains(core.JSON(req), "2026-01-02T00:00:00Z") {
			t.Error(req)
		}
		fmt.Fprint(w, `{"data":[{"business_day":"2026-01-01","gross":"12.34","hidden":"foo"}]}`)
	}))
	defer s.Close()
	c := New(config.Config{PrivateURL: issuer, RuntimeURL: s.URL, Key: "test-key"}, key)
	a := core.Actor{ID: 7, Revision: 9, Name: "成员", Dept: "销售", Role: "member", Login: "member", Active: true}
	if _, err := c.token("test", &a); err != core.Denied {
		t.Fatal("unbound identity obtained a data token")
	}
	a.Filter = &core.RowFilter{Depts: []string{a.Dept}, Fields: []string{"gross", "c2"}}
	res, e := c.Query(context.Background(), 42, a, core.Plan{Source: 8, From: "2026-01-01", To: "2026-01-01", Metrics: []string{"gross"}, Group: "day", FilterBy: "c2", FilterValue: "地区"})
	if e != nil || len(res) != 1 || len(res[0]) != 2 || res[0]["gross"] != json.Number("12.34") || res[0]["day"] != "2026-01-01" {
		t.Fatal(e, res)
	}
	if c.FileKey(42) == c.FileKey(43) {
		t.Fatal("snapshot keys reused")
	}
	w := httptest.NewRecorder()
	c.JWKS(w, nil)
	if !strings.Contains(w.Body.String(), c.kid) || strings.Contains(w.Body.String(), `"d":`) {
		t.Fatal("bad key set")
	}
}
