package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Independent receiver. Reject any new field (including original event text),
// replay under a different body, stale timestamp or altered signature.
func attachHooks(mux *http.ServeMux, secret string) {
	key := sha256.Sum256([]byte(secret))
	var mu sync.Mutex
	bodies := map[string]string{}
	mux.HandleFunc("/hooks/", func(w http.ResponseWriter, r *http.Request) {
		raw, e := io.ReadAll(io.LimitReader(r.Body, 1024))
		id, stamp := r.Header.Get("Webhook-Id"), r.Header.Get("Webhook-Timestamp")
		t, err := strconv.ParseInt(stamp, 10, 64)
		h := hmac.New(sha256.New, key[:])
		h.Write([]byte(id + "." + stamp + "."))
		h.Write(raw)
		expected := "v1," + base64.StdEncoding.EncodeToString(h.Sum(nil))
		if r.Method != "POST" || !strings.HasPrefix(id, "msg_") || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || e != nil || err != nil || time.Now().Unix()-t > 20 || t > time.Now().Unix()+5 || !hmac.Equal([]byte(r.Header.Get("Webhook-Signature")), []byte(expected)) {
			w.WriteHeader(401)
			return
		}
		var payload struct {
			Type      string    `json:"type"`
			Timestamp time.Time `json:"timestamp"`
			Data      struct {
				ID        int64  `json:"id"`
				Workspace int64  `json:"workspaceId"`
				Phase     string `json:"phase"`
			} `json:"data"`
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if dec.Decode(&payload) != nil || dec.Decode(new(any)) != io.EOF || payload.Timestamp.IsZero() || payload.Data.Workspace != 0 || payload.Data.ID != 0 || !(payload.Type == "business.event" && payload.Data.Phase == "received" || payload.Type == "control.test" && payload.Data.Phase == "test") {
			w.WriteHeader(422)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if old, seen := bodies[id]; seen && old != string(raw) {
			w.WriteHeader(409)
			return
		} else if !seen {
			bodies[id] = string(raw)
			if r.URL.Path == "/hooks/retry" {
				w.WriteHeader(503)
				return
			}
			if r.URL.Path == "/hooks/redirect" {
				http.Redirect(w, r, "/hooks/blocked", http.StatusTemporaryRedirect)
				return
			}
		}
		w.WriteHeader(204)
	})
}
