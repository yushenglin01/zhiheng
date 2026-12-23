package channels

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/netpolicy"
)

type Status struct {
	State    string    `json:"state"`
	Attempts int       `json:"attempts"`
	Last     time.Time `json:"last"`
	Next     time.Time `json:"next"`
}
type Native struct {
	c        config.Channel
	mu       sync.Mutex
	state    Status
	sock     *websocket.Conn
	awaiting map[string]chan bool
	auth     sync.Mutex
	token    string
	expiry   time.Time
}

func New(c config.Channel) *Native {
	return &Native{c: c, state: Status{State: "connecting"}, awaiting: map[string]chan bool{}}
}
func (n *Native) Status() Status { n.mu.Lock(); defer n.mu.Unlock(); return n.state }
func (n *Native) touch() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.state.State = "online"
	n.state.Last = time.Now()
	n.state.Next = time.Time{}
}
func pinned(c config.Channel, target string) (*url.URL, error) {
	u, e := url.Parse(target)
	if e != nil {
		return nil, protocolError
	}
	allowed, e := url.Parse(c.Native.Socket)
	if e != nil || u.Scheme != "wss" || allowed.Scheme != "wss" || !strings.EqualFold(u.Host, allowed.Host) || u.User != nil || u.Fragment != "" || u.RawPath != "" || strings.Contains(u.Path, "..") || allowed.Path != "" && allowed.Path != u.Path {
		return nil, protocolError
	}
	return u, nil
}

const dingTopic = "/v1.0/im/bot/messages/get"

func (n *Native) discover(ctx context.Context) (string, error) {
	c := n.c
	switch c.Network {
	case "wecom":
		return c.Native.Socket, nil
	case "feishu":
		var v struct {
			Code int
			Data struct{ URL string }
		}
		if e := n.post(ctx, "/callback/ws/endpoint", obj{"AppID": c.AppID, "AppSecret": c.Native.Secret}, &v); e != nil || v.Code != 0 || v.Data.URL == "" {
			return "", protocolError
		}
		return v.Data.URL, nil
	case "dingtalk":
		var v struct{ Endpoint, Ticket string }
		if e := n.post(ctx, "/v1.0/gateway/connections/open", obj{"clientId": c.AppID, "clientSecret": c.Native.Secret, "subscriptions": []obj{{"type": "CALLBACK", "topic": dingTopic}}, "ua": "zhiheng/1.4"}, &v); e != nil || v.Endpoint == "" || v.Ticket == "" {
			return "", protocolError
		}
		u, e := pinned(c, v.Endpoint)
		if e != nil {
			return "", e
		}
		q := u.Query()
		q.Set("ticket", v.Ticket)
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	return "", protocolError
}
func (n *Native) connect(ctx context.Context) (*websocket.Conn, uint64, error) {
	raw, e := n.discover(ctx)
	if e != nil {
		return nil, 0, e
	}
	u, e := pinned(n.c, raw)
	if e != nil {
		return nil, 0, e
	}
	var svc uint64
	if n.c.Network == "feishu" {
		svc, e = strconv.ParseUint(u.Query().Get("service_id"), 10, 31)
		if e != nil {
			return nil, 0, protocolError
		}
	}
	origin := "https://" + u.Host
	cfg, e := websocket.NewConfig(u.String(), origin)
	if e != nil {
		return nil, 0, protocolError
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	tcp, e := netpolicy.DialServiceTLS(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if e != nil {
		return nil, 0, e
	}
	tcp.SetDeadline(time.Now().Add(10 * time.Second))
	secure := tls.Client(tcp, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()})
	if e = secure.HandshakeContext(ctx); e != nil {
		tcp.Close()
		return nil, 0, e
	}
	socket, e := websocket.NewClient(cfg, secure)
	if e != nil {
		tcp.Close()
		return nil, 0, protocolError
	}
	socket.MaxPayloadBytes = 128 << 10
	if n.c.Network == "wecom" {
		id := "aibot_subscribe_" + config.Random(16)
		var ack wecomFrame
		if e = websocket.JSON.Send(socket, packet("aibot_subscribe", id, obj{"bot_id": n.c.AppID, "secret": n.c.Native.Secret})); e != nil || websocket.JSON.Receive(socket, &ack) != nil || ack.Headers.ID != id || ack.Code == nil || *ack.Code != 0 {
			socket.Close()
			return nil, 0, protocolError
		}
	}
	socket.SetDeadline(time.Time{})
	return socket, svc, nil
}
func packet(cmd, id string, body any) obj {
	return obj{"cmd": cmd, "headers": obj{"req_id": id}, "body": body}
}

type wecomFrame struct {
	Cmd     string `json:"cmd"`
	Headers struct {
		ID string `json:"req_id"`
	} `json:"headers"`
	Code *int `json:"errcode"`
}

func (n *Native) wecomSend(ctx context.Context, body json.RawMessage) error {
	id := "aibot_send_msg_" + config.Random(16)
	ack := make(chan bool, 1)
	n.mu.Lock()
	s := n.sock
	if s == nil || len(n.awaiting) >= 24 {
		n.mu.Unlock()
		return protocolError
	}
	n.awaiting[id] = ack
	n.mu.Unlock()
	defer func() { n.mu.Lock(); delete(n.awaiting, id); n.mu.Unlock() }()
	s.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if e := websocket.JSON.Send(s, packet("aibot_send_msg", id, body)); e != nil {
		return e
	}
	select {
	case ok := <-ack:
		if ok {
			return nil
		}
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(6 * time.Second):
	}
	return protocolError
}

type Receiver func(context.Context, []byte) error

func (n *Native) watch(ctx context.Context, s *websocket.Conn, svc uint64, receive Receiver) {
	n.mu.Lock()
	n.sock = s
	n.mu.Unlock()
	n.touch()
	child, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		s.Close()
		n.mu.Lock()
		n.sock = nil
		for _, a := range n.awaiting {
			select {
			case a <- false:
			default:
			}
		}
		n.mu.Unlock()
	}()
	go func() {
		tick := time.NewTicker(25 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-child.Done():
				s.Close()
				return
			case <-tick.C:
				var e error
				s.SetWriteDeadline(time.Now().Add(5 * time.Second))
				switch n.c.Network {
				case "wecom":
					e = websocket.JSON.Send(s, packet("ping", "ping_"+config.Random(12), obj{}))
				case "feishu":
					e = websocket.Message.Send(s, frame{numbers: [4]uint64{0, 0, svc, 0}, headers: map[string]string{"type": "ping"}}.encode())
				}
				if e != nil {
					s.Close()
					return
				}
			}
		}
	}()
	pieces := assembler{}
	for ctx.Err() == nil {
		s.SetReadDeadline(time.Now().Add(95 * time.Second))
		var raw []byte
		if websocket.Message.Receive(s, &raw) != nil {
			return
		}
		s.SetWriteDeadline(time.Now().Add(8 * time.Second))
		switch n.c.Network {
		case "wecom":
			var v wecomFrame
			if json.Unmarshal(raw, &v) != nil {
				return
			}
			if v.Cmd == "aibot_msg_callback" {
				if receive(ctx, raw) != nil {
					return
				}
			} else if v.Code != nil {
				if strings.HasPrefix(v.Headers.ID, "ping_") && *v.Code != 0 {
					return
				}
				n.mu.Lock()
				if ch := n.awaiting[v.Headers.ID]; ch != nil {
					select {
					case ch <- *v.Code == 0:
					default:
					}
				}
				n.mu.Unlock()
			}
		case "dingtalk":
			var x struct {
				Type    string
				Headers struct {
					Topic     string
					MessageID string
				}
				Data string
			}
			if json.Unmarshal(raw, &x) != nil || x.Headers.MessageID == "" {
				return
			}
			data := ""
			code := 200
			if x.Type == "SYSTEM" && x.Headers.Topic == "ping" {
				data = x.Data
			} else if x.Type == "CALLBACK" && x.Headers.Topic == dingTopic {
				if receive(ctx, []byte(x.Data)) != nil {
					code = 500
				}
			} else if x.Type == "SYSTEM" && x.Headers.Topic == "disconnect" {
				return
			} else {
				continue
			}
			if websocket.JSON.Send(s, obj{"code": code, "headers": obj{"messageId": x.Headers.MessageID, "contentType": "application/json"}, "message": "OK", "data": data}) != nil {
				return
			}
		case "feishu":
			f, e := parseFrame(raw)
			if e != nil {
				return
			}
			if f.numbers[3] == 1 {
				if f.headers["type"] != "event" {
					continue
				}
				b, e := pieces.append(f)
				if e != nil {
					return
				}
				if b == nil {
					continue
				}
				code := 200
				start := time.Now()
				if receive(ctx, b) != nil {
					code = 500
				}
				f.headers["biz_rt"] = strconv.FormatInt(time.Since(start).Milliseconds(), 10)
				f.payload = []byte(core.JSON(obj{"code": code}))
				if websocket.Message.Send(s, f.encode()) != nil {
					return
				}
			}
		}
		n.touch()
	}
}
func reconnectDelay(failures int) time.Duration {
	return time.Duration(min(30, 2<<min(max(failures-1, 0), 4))) * time.Second
}
func (n *Native) Run(ctx context.Context, receive Receiver) {
	failures := 0
	for ctx.Err() == nil {
		started := time.Now()
		s, service, e := n.connect(ctx)
		if e == nil {
			n.watch(ctx, s, service, receive)
			if time.Since(started) > time.Minute {
				failures = 0
			}
		}
		failures++
		delay := reconnectDelay(failures)
		n.mu.Lock()
		n.state.State = "reconnecting"
		n.state.Attempts++
		n.state.Next = time.Now().Add(delay)
		n.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
