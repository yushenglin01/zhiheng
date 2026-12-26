// Package rill is the only component that knows the Rill v0.93.7 wire format.
package rill

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
)

type Client struct {
	spaceID int64
	cfg     config.Config
	key     *rsa.PrivateKey
	http    *http.Client
	kid     string
	mu      sync.Mutex
}

func New(cfg config.Config, key *rsa.PrivateKey) *Client {
	hash := sha256.Sum256(x509.MarshalPKCS1PublicKey(&key.PublicKey))
	return &Client{cfg: cfg, key: key, kid: hex.EncodeToString(hash[:12]), http: netpolicy.Client(25 * time.Second)}
}
func (r *Client) JWKS(w http.ResponseWriter, _ *http.Request) {
	enc := base64.RawURLEncoding.EncodeToString
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(obj{"keys": []obj{{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": r.kid, "n": enc(r.key.N.Bytes()), "e": enc(big.NewInt(int64(r.key.E)).Bytes())}}})
}
func Instance(id int64) string { return "zh_v3_" + strconv.FormatInt(id, 10) }
func (r *Client) ForSpace(id int64) *Client {
	return &Client{spaceID: id, cfg: r.cfg, key: r.key, http: r.http, kid: r.kid}
}
func (r *Client) instance(id int64) string {
	if r.spaceID == 0 {
		return Instance(id)
	}
	return fmt.Sprintf("zh_s%d_v3_%d", r.spaceID, id)
}
func (r *Client) feedPrefix() string {
	if r.spaceID == 0 {
		return r.cfg.PrivateURL
	}
	return fmt.Sprintf("%s/w/%d", r.cfg.PrivateURL, r.spaceID)
}
func (r *Client) FileKey(id int64) string {
	mac := hmac.New(sha256.New, []byte(r.cfg.Key))
	if r.spaceID != 0 {
		fmt.Fprintf(mac, "workspace/%d/", r.spaceID)
	}
	fmt.Fprintf(mac, "snapshot/v1/%d", id)
	return hex.EncodeToString(mac.Sum(nil)) + ".csv"
}
func (r *Client) token(id string, a *core.Actor) (string, error) {
	now := time.Now()
	c := jwt.MapClaims{"iss": r.cfg.PrivateURL, "aud": []string{r.cfg.RuntimeURL}, "iat": now.Unix(), "nbf": now.Add(-time.Second * 5).Unix(), "exp": now.Add(time.Second * 60).Unix()}
	if a == nil {
		c["sub"] = "publisher"
		c["sys"] = []int{1}
	} else {
		if !a.Active || !a.Valid() {
			return "", core.Denied
		}
		c["sub"] = fmt.Sprintf("user-%d-v%d", a.ID, a.Revision)
		c["ins"] = map[string][]int{id: {0x17}}
		filter := a.Filter
		if a.MustChange || filter == nil || filter.Empty() || len(filter.Fields) == 0 {
			return "", core.Denied
		}
		c["attr"] = obj{"zh_role": a.Role, "zh_dept": "D" + a.Dept, "zh_login": a.Login, "zh_depts": filter.Encoded(), "zh_all": strconv.FormatBool(filter.All), "zh_self": strconv.FormatBool(filter.Self), "zh_fields": "|" + strings.Join(filter.Fields, "|") + "|"}
	}
	t := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
	t.Header["kid"] = r.kid
	return t.SignedString(r.key)
}
func (r *Client) call(ctx context.Context, path, id string, a *core.Actor, arg, out any) (int, error) {
	token, e := r.token(id, a)
	if e != nil {
		return 0, e
	}
	verb := "GET"
	var b io.Reader
	if arg != nil {
		verb = "POST"
		b = strings.NewReader(core.JSON(arg))
	}
	req, e := http.NewRequestWithContext(ctx, verb, r.cfg.RuntimeURL+"/v1/"+path, b)
	if e != nil {
		return 0, e
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, e := r.http.Do(req)
	if e != nil {
		return 0, core.EngineDown
	}
	defer resp.Body.Close()
	code := resp.StatusCode
	if code != 200 {
		if code == 403 && a != nil {
			return code, core.Denied
		}
		if code != 404 {
			slog.Warn("rill request failed", "instance", id, "path", path, "status", code)
		}
		return code, core.EngineDown
	}
	if out != nil {
		dec := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
		dec.UseNumber()
		if dec.Decode(out) != nil {
			return code, core.EngineDown
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
	}
	return code, nil
}
func (r *Client) Ping(ctx context.Context) bool {
	_, e := r.call(ctx, "ping", "", nil, nil, nil)
	return e == nil
}
func (r *Client) Build(ctx context.Context, release int64, s core.Spec, cols []core.Column) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := r.instance(release)
	files, e := Compile(s, cols, fmt.Sprintf("%s/data/%d/%s", r.feedPrefix(), release, r.FileKey(release)))
	if e != nil {
		return e
	}
	base := "instances/" + id
	code, e := r.call(ctx, base, id, nil, nil, nil)
	if code == 404 {
		dir, e := materialize(r.cfg.ProjectPath, id, files)
		if e != nil {
			return fmt.Errorf("write Rill project: %w", e)
		}
		_, e = r.call(ctx, "instances", id, nil, obj{"instanceId": id, "environment": "prod", "olapConnector": "duckdb", "repoConnector": "repo", "connectors": []obj{
			{"name": "repo", "type": "file", "config": obj{"dsn": dir}}, {"name": "duckdb", "type": "duckdb", "config": obj{}},
		}}, nil)
		if e != nil {
			return e
		}
	} else if e != nil {
		return e
	}
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return core.Fail(504, "加载指标超时，已保留上一版")
		case <-tick.C:
		}
		var state struct {
			Resources []struct {
				Meta struct {
					Name                            struct{ Name string }
					ReconcileStatus, ReconcileError string
				}
			}
		}
		if _, e = r.call(ctx, base+"/resources", id, nil, nil, &state); e != nil {
			return e
		}
		ready := map[string]bool{}
		for _, v := range state.Resources {
			if v.Meta.ReconcileError != "" {
				// Only log category and resource. Rill errors can include secret snapshot URLs.
				slog.Warn("reconciliation failed", "id", id, "resource", v.Meta.Name.Name)
				return core.Fail(422, "Rill 无法加载 "+v.Meta.Name.Name+"，请检查数据类型与指标映射")
			}
			if strings.HasSuffix(v.Meta.ReconcileStatus, "IDLE") {
				ready[v.Meta.Name.Name] = true
			}
		}
		if ready["zh_input"] && ready["zh_fact"] && ready["zh_view"] && ready["zh_link"] && ready["zh_explore"] {
			return nil
		}
	}
}
func (r *Client) Drop(ctx context.Context, release int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := r.instance(release)
	code, e := r.call(ctx, "instances/"+id, id, nil, obj{}, nil)
	if e != nil && code != 404 {
		return e
	}
	return os.RemoveAll(filepath.Join(r.cfg.ProjectPath, id))
}
func (r *Client) Exists(ctx context.Context, rid int64) bool {
	id := r.instance(rid)
	code, _ := r.call(ctx, "instances/"+id, id, nil, nil, nil)
	return code == 200
}
func (r *Client) Query(ctx context.Context, rid int64, a core.Actor, p core.Plan) ([]core.Row, error) {
	return r.QueryAcross(ctx, rid, a, p, "")
}
func (r *Client) QueryAcross(ctx context.Context, rid int64, a core.Actor, p core.Plan, across string) ([]core.Row, error) {
	id := r.instance(rid)
	end, e := time.Parse(time.DateOnly, p.To)
	if e != nil {
		return nil, core.Bad("日期无效")
	}
	req := obj{"timeRange": obj{"start": p.From + "T00:00:00Z", "end": end.AddDate(0, 0, 1).Format(time.RFC3339)}, "limit": 501}
	var ms []obj
	for _, m := range p.Metrics {
		ms = append(ms, obj{"name": m})
	}
	req["measures"] = ms
	if p.Group != "" {
		dim := p.Group
		sort := obj{"name": p.Metrics[0], "desc": true}
		if dim == "day" {
			dim = "business_day"
			sort = obj{"name": dim, "desc": false}
		}
		dims := []obj{{"name": dim}}
		if across != "" {
			k := across
			if k == "day" {
				k = "business_day"
			}
			dims = append(dims, obj{"name": k})
		}
		req["dimensions"] = dims
		req["sort"] = []obj{sort}
	}
	if p.FilterBy != "" {
		req["where"] = obj{"cond": obj{"op": "OPERATION_EQ", "exprs": []obj{{"ident": p.FilterBy}, {"val": p.FilterValue}}}}
	}
	var response struct {
		Data []core.Row `json:"data"`
	}
	_, e = r.call(ctx, "instances/"+id+"/queries/metrics-views/zh_view/aggregation", id, &a, req, &response)
	if e != nil {
		return nil, e
	}
	rows := make([]core.Row, 0, len(response.Data))
	for _, in := range response.Data {
		row := core.Row{}
		for _, k := range p.Metrics {
			v, ok := in[k]
			if !ok {
				return nil, core.EngineDown
			}
			switch vv := v.(type) {
			case json.Number, nil:
				row[k] = v
			case string:
				if _, e := strconv.ParseFloat(vv, 64); e != nil || !json.Valid([]byte(vv)) {
					return nil, core.EngineDown
				}
				row[k] = json.Number(vv)
			default:
				return nil, core.EngineDown
			}
		}
		for _, key := range []string{p.Group, across} {
			if key == "" {
				continue
			}
			name := key
			if key == "day" {
				name = "business_day"
			}
			value, ok := in[name]
			if !ok {
				return nil, core.EngineDown
			}
			row[key] = value
		}
		rows = append(rows, row)
	}
	return rows, nil
}
func ServeCSV(w http.ResponseWriter, req *http.Request, b []byte, created time.Time) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	http.ServeContent(w, req, "source.csv", created, bytes.NewReader(b))
}
