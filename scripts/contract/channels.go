package main

import (
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"zhiheng/sdk/relay"
)

// Simulates a private gateway that verifies the signed envelope, checks
// native message addressing and accepts only the fixture's department total.
func attachChannels(mux *http.ServeMux, secret string) {
	var mu sync.Mutex
	seen := map[string]string{}
	mux.HandleFunc("POST /im/{network}", func(w http.ResponseWriter, r *http.Request) {
		n := r.PathValue("network")
		key := sha256.Sum256([]byte(secret + n + "out"))
		raw, e := io.ReadAll(io.LimitReader(r.Body, 65537))
		x, err := relay.Decode(key[:], 0, n, "bot-"+n, r.Header, raw)
		if e != nil || err != nil || (x.Recipient != "staff01" && (n != "wecom" || x.Recipient != "staff02" && x.Recipient != "staff03")) || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			w.WriteHeader(403)
			return
		}
		var v struct {
			ChatID, MsgType, RobotCode, MsgKey, MsgParam, Content string
			Receive                                               string `json:"receive_id"`
			Kind                                                  string `json:"msg_type"`
			UserIDs                                               []string
			Markdown                                              struct{ Content string }
		}
		if json.Unmarshal(x.Body, &v) != nil {
			w.WriteHeader(400)
			return
		}
		var t struct{ Text, Content string }
		msg := ""
		switch n {
		case "feishu":
			if v.Kind == "text" && v.Receive == x.Recipient && json.Unmarshal([]byte(v.Content), &t) == nil {
				msg = t.Text
			}
		case "wecom":
			if v.ChatID == x.Recipient && v.MsgType == "markdown" {
				msg = v.Markdown.Content
			}
		case "dingtalk":
			if len(v.UserIDs) == 1 && v.UserIDs[0] == x.Recipient && v.RobotCode == x.AppID && v.MsgKey == "sampleText" && json.Unmarshal([]byte(v.MsgParam), &t) == nil {
				msg = t.Content
			}
		}
		if x.Card != nil {
			c := x.Card
			ok := n == "wecom" && strings.Contains(c.URL, "/workflows?tab=") && strings.Contains(c.URL, "&space=0") && !strings.Contains(c.URL, "ticket") && c.RunID > 0 && msg != "" && !strings.Contains(msg, "5400")
			if c.Kind == "review" {
				ok = ok && (x.Recipient == "staff02" || x.Recipient == "staff03") && c.Recipients == 1 && len(c.Ticket) == 64 && len(c.Choices) == 2 && c.ExpiresAt != nil
			} else {
				ok = ok && c.Kind == "report" && c.Ticket == "" && len(c.Choices) == 0 && (x.Recipient == "staff01" || x.Recipient == "staff03")
			}
			if !ok {
				w.WriteHeader(422)
				return
			}
			w.WriteHeader(204)
			return
		}
		if !strings.Contains(msg, "私聊已连接") && !strings.Contains(msg, "已恢复默认模型") {
			if n == "dingtalk" || x.Recipient == "staff02" {
				if !strings.Contains(msg, "已完成") || strings.Contains(msg, "收入") || strings.Contains(msg, "5400") {
					w.WriteHeader(422)
					return
				}
			} else if !strings.Contains(msg, "华东运营") || !strings.Contains(msg, "收入 5400.5") || strings.Contains(msg, "管控") {
				w.WriteHeader(422)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			id := r.Header.Get("Webhook-Id")
			if old, ok := seen[id]; ok {
				if old != string(raw) {
					w.WriteHeader(409)
					return
				}
			} else {
				seen[id] = string(raw)
				if n == "wecom" {
					w.WriteHeader(503)
					return
				}
				if n == "feishu" {
					w.WriteHeader(400)
					return
				}
			}
		}
		w.WriteHeader(204)
	})
}
