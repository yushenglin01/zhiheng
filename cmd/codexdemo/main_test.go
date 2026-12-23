package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDemoExchange(t *testing.T) {
	mu.Lock()
	lastPoll = time.Time{}
	mu.Unlock()
	tmp := t.TempDir()
	appKey, workerKey := strings.Repeat("a", 64), strings.Repeat("b", 64)
	server := func(name, secret string, handle http.HandlerFunc) *httptest.Server {
		path := filepath.Join(tmp, name)
		if e := os.WriteFile(path, []byte(secret), 0600); e != nil {
			t.Fatal(e)
		}
		srv := httptest.NewServer(protected(path, handle))
		t.Cleanup(srv.Close)
		return srv
	}
	app := server("app", appKey, chat)
	host := server("worker", workerKey, worker)
	type response struct {
		status int
		body   string
	}
	send := func(method, url, key, body string) response {
		req, _ := http.NewRequest(method, url, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+key)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Error(e)
			return response{}
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return response{res.StatusCode, string(data)}
	}
	path := app.URL + "/v1/chat/completions"
	if send("GET", host.URL+"/next", appKey, "").status != 401 || send("HEAD", path, workerKey, "").status != 401 {
		t.Fatal("keys not isolated")
	}
	if send("HEAD", path, appKey, "").status != 503 {
		t.Fatal("idle worker should be offline")
	}
	next := make(chan response, 1)
	go func() { next <- send("GET", host.URL+"/next", workerKey, "") }()
	limit := time.Now().Add(2 * time.Second)
	for send("HEAD", path, appKey, "").status != 200 {
		if time.Now().After(limit) {
			t.Fatal("worker unavailable")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if send("POST", path, appKey, "invalid").status != 400 || send("POST", path, appKey, strings.Repeat(" ", 33000)+"{}").status != 400 {
		t.Fatal("body limit")
	}
	result := make(chan response, 1)
	go func() { result <- send("POST", path, appKey, `{"model":"synthetic"}`) }()
	task := <-next
	var j job
	if task.status != 200 || json.Unmarshal([]byte(task.body), &j) != nil || len(j.ID) != 32 {
		t.Fatal("queue")
	}
	if send("POST", path, appKey, "{}").status != 429 {
		t.Fatal("parallel quota")
	}
	answer := `{"status":200,"body":{"ok":true}}`
	if send("POST", host.URL+"/reply/unknown", workerKey, answer).status != 409 {
		t.Fatal("bad job")
	}
	if send("POST", host.URL+"/reply/"+j.ID, workerKey, answer).status != 204 {
		t.Fatal("reply")
	}
	if r := <-result; r.status != 200 || r.body != `{"ok":true}` {
		t.Fatal(r)
	}
	if send("POST", host.URL+"/reply/"+j.ID, workerKey, answer).status != 409 {
		t.Fatal("stale reply")
	}
}
