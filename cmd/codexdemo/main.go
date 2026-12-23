// In-memory exchange between the preview and its one authenticated host worker.
// The container cannot fetch URLs, read the host's login, or launch commands.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
)

type job struct {
	ID      string          `json:"id"`
	Request json.RawMessage `json:"request"`
	reply   chan answer
}
type answer struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

var jobs = make(chan *job)
var mu sync.Mutex
var current *job
var lastPoll time.Time

func protected(file string, next http.HandlerFunc) http.Handler {
	key, err := os.ReadFile(file)
	if err != nil || len(key) != 64 {
		log.Fatal("missing bridge credential")
	}
	token := []byte("Bearer " + string(key))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), token) != 1 {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		next(w, r)
	})
}
func chat(w http.ResponseWriter, r *http.Request) {
	if r.URL.RequestURI() != "/v1/chat/completions" {
		w.WriteHeader(404)
		return
	}
	mu.Lock()
	live := current != nil || time.Since(lastPoll) < 17*time.Second
	mu.Unlock()
	if !live {
		w.WriteHeader(503)
		return
	}
	if r.Method == "HEAD" {
		w.WriteHeader(200)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32768))
	if err != nil || !json.Valid(data) {
		w.WriteHeader(400)
		return
	}
	var id [16]byte
	rand.Read(id[:])
	j := &job{hex.EncodeToString(id[:]), data, make(chan answer, 1)}
	mu.Lock()
	if current != nil {
		mu.Unlock()
		w.WriteHeader(429)
		return
	}
	current = j
	mu.Unlock()
	defer func() { mu.Lock(); current = nil; mu.Unlock() }()
	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()
	select {
	case jobs <- j:
	case <-time.After(2200 * time.Millisecond):
		w.WriteHeader(503)
		return
	case <-ctx.Done():
		return
	}
	select {
	case resp := <-j.reply:
		w.WriteHeader(resp.Status)
		w.Write(resp.Body)
	case <-ctx.Done():
		w.WriteHeader(504)
	}
}
func worker(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.RequestURI() == "/next" {
		mu.Lock()
		lastPoll = time.Now()
		mu.Unlock()
		select {
		case j := <-jobs:
			json.NewEncoder(w).Encode(j)
		case <-time.After(12 * time.Second):
			w.WriteHeader(204)
		case <-r.Context().Done():
		}
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(404)
		return
	}
	var resp answer
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&resp) != nil || len(resp.Body) == 0 || (resp.Status != 200 && resp.Status != 400 && resp.Status != 502 && resp.Status != 504) {
		w.WriteHeader(400)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if current == nil || r.URL.RequestURI() != "/reply/"+current.ID {
		w.WriteHeader(409)
		return
	}
	select {
	case current.reply <- resp:
		w.WriteHeader(204)
	default:
		w.WriteHeader(409)
	}
}
func serve(addr, file string, h http.HandlerFunc) {
	s := &http.Server{Addr: addr, Handler: protected(file, h), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 31 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	log.Fatal(s.ListenAndServe())
}
func main() {
	go serve(":8788", "/demo/worker.key", worker)
	serve(":8787", "/demo/app.key", chat)
}
