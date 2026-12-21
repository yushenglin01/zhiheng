package channels

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"zhiheng/internal/config"
)

func TestPinnedSocketAndBackoff(t *testing.T) {
	c := config.Channel{Native: &config.NativeBot{Socket: "wss://office.internal:8443/bot"}}
	for _, value := range []string{"ws://office.internal:8443/bot", "wss://office.internal:8443/other", "wss://x@office.internal:8443/bot", "wss://office.internal/bot", "wss://other.internal:8443/bot", "wss://office.internal:8443/%62ot"} {
		if _, e := pinned(c, value); e == nil {
			t.Fatal("accepted unexpected target", value)
		}
	}
	if _, e := pinned(c, c.Native.Socket+"?ticket=opaque"); e != nil {
		t.Fatal(e)
	}
	for i, sec := range []int{2, 4, 8, 16, 30, 30} {
		if reconnectDelay(i+1) != time.Duration(sec)*time.Second {
			t.Fatal(i)
		}
	}
}
func TestFragmentOrderAndLimits(t *testing.T) {
	f := frame{numbers: [4]uint64{15, 2, 11, 1}, headers: map[string]string{"sum": "2", "seq": "1", "type": "event", "message_id": "fixture"}, logID: []byte("id"), payload: []byte("end")}
	b := f.encode()
	g, e := parseFrame(b)
	if e != nil || !bytes.Equal(g.encode(), b) {
		t.Fatal(e)
	}
	a := assembler{}
	for i := 0; i < 2; i++ {
		if part, e := a.append(g); e != nil || part != nil {
			t.Fatal(e)
		}
	}
	g.payload = []byte("changed")
	if _, e := a.append(g); e == nil {
		t.Fatal("conflicting duplicate")
	}
	g.headers["seq"] = "0"
	g.payload = []byte("start-")
	if v, e := a.append(g); e != nil || string(v) != "start-end" || len(a) > 0 {
		t.Fatal(e)
	}
	if _, e := parseFrame(b[:len(b)-1]); e == nil {
		t.Fatal("truncated frame")
	}
	for _, sum := range []string{"17", "0", "-1", "garbage"} {
		g.headers["sum"] = sum
		if _, e := a.append(g); e == nil {
			t.Fatal(sum)
		}
	}
}
func TestBotMediaOnlyInPrivate(t *testing.T) {
	c := config.Channel{Network: "feishu", AppID: "bot", Tenant: "corp", Rooms: []string{"approved"}}
	raw := `{"schema":"2.0","header":{"event_type":"im.message.receive_v1","app_id":"bot","tenant_key":"corp"},"event":{"sender":{"sender_id":{"open_id":"staff"},"sender_type":"user","tenant_key":"corp"},"message":{"message_id":"m","chat_id":"approved","chat_type":"p2p","message_type":"file","content":"{\"file_key\":\"asset1\",\"file_name\":\"note.txt\",\"text\":\"/new\"}"}}}`
	if _, e := Decode(c, []byte(raw)); e == nil {
		t.Fatal("media on relay")
	}
	c.Native = &config.NativeBot{Media: true}
	if v, e := Decode(c, []byte(raw)); e != nil || v.File.Key != "asset1" || v.Text == "/new" {
		t.Fatal(e)
	}
	for _, s := range []string{strings.Replace(raw, "p2p", "group", 1), strings.Replace(raw, "asset1", "../secret", 1), strings.Replace(raw, "note.txt", "/secret", 1)} {
		if _, e := Decode(c, []byte(s)); e == nil {
			t.Fatal("accepted invalid file")
		}
	}
}
