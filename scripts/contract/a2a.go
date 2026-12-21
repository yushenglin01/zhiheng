package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

func servePeer(mux *http.ServeMux, secret string) {
	type M = map[string]any
	mux.HandleFunc("GET /peer/card", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(403)
			return
		}
		send(w, M{"protocolVersion": "0.3.0", "capabilities": M{"streaming": true}, "skills": []M{{"id": "qa_a"}, {"id": "qa_sse"}}})
	})
	mux.HandleFunc("POST /peer", func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID      string `json:"id"`
			Version string `json:"jsonrpc"`
			Method  string `json:"method"`
			Params  struct {
				Message struct {
					Kind  string `json:"kind"`
					Role  string `json:"role"`
					ID    string `json:"messageId"`
					Parts []struct {
						Kind string `json:"kind"`
						Text string `json:"text"`
					} `json:"parts"`
					Metadata struct {
						Skill string `json:"skillId"`
					} `json:"metadata"`
				} `json:"message"`
				ID     string          `json:"id"`
				Config json.RawMessage `json:"configuration"`
			} `json:"params"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("Cookie") != "" || dec.Decode(&msg) != nil || msg.Version != "2.0" || msg.ID == "" {
			w.WriteHeader(403)
			return
		}
		artifact := M{"artifactId": "demo", "parts": []M{{"kind": "text", "text": "来自受控对端的答复"}}}
		response := func(result M) M { return M{"jsonrpc": "2.0", "id": msg.ID, "result": result} }
		task := M{"id": "peer-fixture", "kind": "task", "contextId": "local", "status": M{"state": "working"}}
		if msg.Method == "tasks/get" && msg.Params.ID == "peer-fixture" {
			task["status"] = M{"state": "completed"}
			task["artifacts"] = []M{artifact}
			send(w, response(task))
			return
		}
		m := msg.Params.Message
		if m.Role != "user" || m.Kind != "message" || m.ID == "" || len(m.Parts) != 1 || m.Parts[0].Text != "核对受控调用" || m.Parts[0].Kind != "text" {
			w.WriteHeader(400)
			return
		}
		if msg.Method == "message/send" && m.Metadata.Skill == "qa_a" {
			send(w, response(task))
			return
		}
		if msg.Method != "message/stream" || m.Metadata.Skill != "qa_sse" {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, v := range []M{task, {"kind": "artifact-update", "taskId": "peer-fixture", "contextId": "local", "artifact": artifact, "lastChunk": true}, {"kind": "status-update", "taskId": "peer-fixture", "contextId": "local", "status": M{"state": "completed"}, "final": true}} {
			data, _ := json.Marshal(response(v))
			fmt.Fprintf(w, "data: %s\n\n", data)
			w.(http.Flusher).Flush()
		}
	})
}
