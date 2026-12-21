package config

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestRobotConfig(t *testing.T) {
	key := func(b byte) string { return "whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }
	ch := Channel{Name: "test", Network: "dingtalk", AppID: "robot", Tenant: "tenant", Incoming: key(1), Outgoing: key(2), Endpoint: "https://gateway/return"}
	for i, change := range []func(*Channel){nil, func(c *Channel) { c.Outgoing = c.Incoming }, func(c *Channel) { c.Tenant = "" }, func(c *Channel) { c.Endpoint = "http://gateway" }, func(c *Channel) { c.Network = "other" }, func(c *Channel) { c.Endpoint += "?key=secret" }, func(c *Channel) { c.SpaceID = 9 }} {
		x := ch
		if change != nil {
			change(&x)
		}
		s := Services{Channels: map[string]Channel{"office": x}}
		if (s.validateChannels() == nil) != (i == 0) {
			t.Fatalf("validation case %d", i)
		}
	}
	secondary := ch
	secondary.Incoming = key(3)
	secondary.Outgoing = key(4)
	secondary.SpaceID = 2
	s := Services{Channels: map[string]Channel{"first": ch, "second": secondary}}
	if s.validateChannels() == nil {
		t.Fatal("accepted duplicate forwarded robot")
	}
	secondary.AppID = "other"
	s.Channels["second"] = secondary
	if s.validateChannels() != nil {
		t.Fatal("distinct robots rejected")
	}
	s.Hooks = map[string]Webhook{"first": {Key: ch.Incoming}}
	if s.validateChannels() == nil {
		t.Fatal("shared inbound and webhook key")
	}
}
