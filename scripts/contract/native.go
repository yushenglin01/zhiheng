package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/websocket"
	"google.golang.org/protobuf/encoding/protowire"
)

type fields = map[string]any

// Independent wire encoder used only in the disposable HTTPS/WSS fixture.
func larkPacket(payload []byte, i int) []byte {
	var b []byte
	for j, v := range []uint64{19, 7, 11, 1} {
		b = protowire.AppendVarint(protowire.AppendTag(b, protowire.Number(j+1), 0), v)
	}
	for k, v := range map[string]string{"sum": "2", "seq": strconv.Itoa(i), "type": "event", "message_id": "piece-key"} {
		h := protowire.AppendString([]byte{10}, k)
		h = protowire.AppendString(append(h, 18), v)
		b = protowire.AppendBytes(append(b, 42), h)
	}
	return protowire.AppendBytes(append(b, 66), payload)
}
func simulateBot(s *websocket.Conn, network, secret string, count *atomic.Int32) {
	defer s.Close()
	s.SetDeadline(time.Now().Add(10 * time.Second))
	ack := func(v fields) error { return websocket.JSON.Send(s, fields{"errcode": 0, "headers": v["headers"]}) }
	switch network {
	case "wecom":
		var v fields
		if websocket.JSON.Receive(s, &v) != nil || v["cmd"] != "aibot_subscribe" {
			return
		}
		b, ok := v["body"].(map[string]any)
		if !ok || b["secret"] != secret+network || b["bot_id"] != "ws-wecom" || ack(v) != nil {
			return
		}
	case "dingtalk":
		if s.Request().URL.Query().Get("ticket") != "valid" {
			return
		}
		if websocket.JSON.Send(s, fields{"type": "SYSTEM", "headers": fields{"topic": "ping", "messageId": "ping1"}, "data": "{}"}) != nil {
			return
		}
		var v fields
		if websocket.JSON.Receive(s, &v) != nil || v["code"] != float64(200) || v["data"] != "{}" {
			return
		}
	}
	if count.Add(1) == 1 {
		return
	} // force a transport-level reconnect
	s.SetDeadline(time.Time{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var b []byte
			if websocket.Message.Receive(s, &b) != nil {
				return
			}
			if network == "feishu" {
				if bytes.Contains(b, []byte("ping")) {
					if websocket.Message.Send(s, []byte{8, 0, 16, 0, 24, 11, 32, 0}) != nil {
						return
					}
				} else if !bytes.Contains(b, []byte(`"code":200`)) {
					return
				}
				continue
			}
			var v fields
			if json.Unmarshal(b, &v) != nil {
				return
			}
			if network == "wecom" {
				if v["cmd"] == "aibot_send_msg" {
					body, ok := v["body"].(map[string]any)
					if !ok || body["chatid"] != "self" || body["msgtype"] != "markdown" {
						return
					}
				} else if v["cmd"] != "ping" {
					return
				}
				if ack(v) != nil {
					return
				}
			} else if v["code"] != float64(200) {
				return
			}
		}
	}()
	tick := time.NewTicker(130 * time.Millisecond)
	defer tick.Stop()
	last := ""
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			b, e := os.ReadFile("/qa/im-" + network)
			if e != nil || !json.Valid(b) || string(b) == last {
				continue
			}
			last = string(b)
			for j := 0; j < 2; j++ { // each callback is intentionally duplicated
				s.SetWriteDeadline(time.Now().Add(3 * time.Second))
				switch network {
				case "wecom":
					e = websocket.Message.Send(s, string(b))
				case "dingtalk":
					e = websocket.JSON.Send(s, fields{"type": "CALLBACK", "headers": fields{"topic": "/v1.0/im/bot/messages/get", "messageId": "test1"}, "data": string(b)})
				case "feishu":
					if websocket.Message.Send(s, larkPacket(b[len(b)/2:], 1)) != nil {
						return
					}
					e = websocket.Message.Send(s, larkPacket(b[:len(b)/2], 0))
				}
				if e != nil {
					return
				}
			}
		}
	}
}

func attachBots(mux *http.ServeMux, secret string) {
	for _, network := range []string{"feishu", "dingtalk", "wecom"} {
		count := new(atomic.Int32)
		mux.Handle("/ws/"+network, websocket.Handler(func(s *websocket.Conn) { simulateBot(s, network, secret, count) }))
	}
	for route, kind := range map[string]string{"/callback/ws/endpoint": "lark", "/v1.0/gateway/connections/open": "ding", "/open-apis/auth/v3/tenant_access_token/internal": "larktoken", "/v1.0/oauth2/accessToken": "dingtoken"} {
		mux.HandleFunc("POST "+route, func(w http.ResponseWriter, r *http.Request) {
			var v fields
			if json.NewDecoder(r.Body).Decode(&v) != nil {
				w.WriteHeader(400)
				return
			}
			switch kind {
			case "lark":
				if v["AppID"] == "ws-feishu" && v["AppSecret"] == secret+"feishu" {
					send(w, fields{"code": 0, "data": fields{"URL": "wss://fixture:9443/ws/feishu?service_id=11"}})
					return
				}
			case "ding":
				if v["clientId"] == "ws-dingtalk" && v["clientSecret"] == secret+"dingtalk" && v["subscriptions"] != nil {
					send(w, fields{"endpoint": "wss://fixture:9443/ws/dingtalk", "ticket": "valid"})
					return
				}
			case "dingtoken":
				if v["appKey"] == "ws-dingtalk" && v["appSecret"] == secret+"dingtalk" {
					send(w, fields{"accessToken": "ding-test", "expireIn": 3600})
					return
				}
			case "larktoken":
				if v["app_id"] == "ws-feishu" && v["app_secret"] == secret+"feishu" {
					send(w, fields{"code": 0, "tenant_access_token": "lark-test", "expire": 3600})
					return
				}
			}
			w.WriteHeader(403)
		})
	}
	mux.HandleFunc("POST /v1.0/robot/oToMessages/batchSend", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			RobotCode, MsgKey string
			UserIDs           []string
		}
		if r.Header.Get("x-acs-dingtalk-access-token") != "ding-test" || json.NewDecoder(r.Body).Decode(&p) != nil || p.RobotCode != "ws-dingtalk" || p.MsgKey != "sampleText" || len(p.UserIDs) != 1 || p.UserIDs[0] != "self" {
			w.WriteHeader(403)
			return
		}
		send(w, fields{"processQueryKey": "accepted"})
	})
	var mu sync.Mutex
	body := "文档原文"
	rev := 1
	var counter atomic.Int32
	var patches atomic.Int32
	mux.HandleFunc("/open-apis/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lark-test" {
			w.WriteHeader(403)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/open-apis/")
		ok := func(v any) { send(w, fields{"code": 0, "data": v}) }
		q := r.URL.Query()
		switch {
		case path == "im/v1/messages" && r.Method == "POST":
			var p fields
			if json.NewDecoder(r.Body).Decode(&p) != nil || p["receive_id"] != "self" || q.Get("receive_id_type") != "open_id" || p["uuid"] == nil {
				w.WriteHeader(400)
				return
			}
			ok(fields{"message_id": fmt.Sprintf("msg_%d", counter.Add(1))})
		case strings.HasPrefix(path, "im/v1/messages/msg_") && r.Method == "PATCH":
			var p struct{ Content string }
			if json.NewDecoder(r.Body).Decode(&p) != nil || !strings.Contains(p.Content, "plain_text") {
				w.WriteHeader(400)
				return
			}
			patches.Add(1)
			ok(fields{})
		case strings.Contains(path, "/resources/") && r.Method == "GET":
			if strings.HasSuffix(path, "/voice") {
				w.Write(soundResult())
				return
			}
			if strings.HasSuffix(path, "/delay") {
				time.Sleep(3 * time.Second)
			}
			if q.Get("type") == "image" {
				w.Write(imageResult())
				return
			}
			w.Write([]byte("渠道附件验证，原文可读"))
		case path == "im/v1/files" && r.Method == "POST":
			f, h, e := r.FormFile("file")
			if e != nil || h.Size < 20 || r.FormValue("file_type") != "stream" {
				w.WriteHeader(400)
				return
			}
			f.Close()
			ok(fields{"file_key": "qa_upload"})
		case path == "calendar/v4/calendars/calendar01/events" && q.Get("end_time") != "" && q.Get("start_time") != "":
			ok(fields{"items": []fields{{"summary": "项目周会", "start_time": fields{"timestamp": q.Get("start_time")}, "end_time": fields{"timestamp": q.Get("end_time")}}}})
		case path == "docx/v1/documents/doc01":
			mu.Lock()
			defer mu.Unlock()
			ok(fields{"document": fields{"title": "测试手册", "revision_id": rev}})
		case path == "docx/v1/documents/doc01/raw_content":
			mu.Lock()
			defer mu.Unlock()
			ok(fields{"content": fmt.Sprintf("%s · 已更新 %d 次", body, patches.Load())})
		case path == "docx/v1/documents/doc01/blocks/doc01/children" && r.Method == "POST":
			mu.Lock()
			defer mu.Unlock()
			var p struct {
				Index    int
				Children []struct {
					Text struct {
						Elements []struct {
							Run struct{ Content string } `json:"text_run"`
						}
					}
				}
			}
			if json.NewDecoder(r.Body).Decode(&p) != nil || p.Index != -1 || len(p.Children) != 1 || len(p.Children[0].Text.Elements) != 1 || q.Get("client_token") == "" || q.Get("document_revision_id") != strconv.Itoa(rev) {
				w.WriteHeader(409)
				return
			}
			body += "\n" + p.Children[0].Text.Elements[0].Run.Content
			rev++
			ok(fields{"children": []fields{{"block_id": "added"}}})
		default:
			w.WriteHeader(404)
		}
	})
}
