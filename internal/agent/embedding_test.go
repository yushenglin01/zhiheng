package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"zhiheng/internal/config"
)

func TestPrivateVectorReranking(t *testing.T) {
	valid := `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]},{"index":2,"embedding":[2,0]}]}`
	for _, raw := range []string{valid, `{}`, `{"data":[{"index":1,"embedding":[0,1]},{"index":1,"embedding":[1,0]},{"index":2,"embedding":[2,0]}]}`, `{"data":[{"index":1,"embedding":[0,0]},{"index":0,"embedding":[1,0]},{"index":2,"embedding":[2,0]}]}`, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]},{"index":2,"embedding":[2]}]}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer sample" {
				t.Error("wrong target")
			}
			w.Write([]byte(raw))
		}))
		hits := []Hit{{ID: "A", Content: "one"}, {ID: "B", Content: "two", Revision: 7}}
		out, e := Rerank(context.Background(), config.Embedding{Endpoint: srv.URL + "/v1", Name: "local", Key: "sample"}, "问题", hits)
		srv.Close()
		if raw == valid {
			if e != nil || out[0].ID != "B" || out[0].Revision != 7 || hits[0].ID != "A" {
				t.Fatal(out, e)
			}
		} else if e == nil {
			t.Fatal("accepted invalid response")
		}
	}
}
