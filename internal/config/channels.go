package config

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"zhiheng/internal/core"
)

// Each robot belongs to a single workspace. Configure separate ingress and
// egress credentials so a signed outbound reply cannot become a new request.
type NativeBot struct {
	Secret    string            `json:"secret"`
	Socket    string            `json:"socket"`
	Media     bool              `json:"media,omitempty"`
	STT       string            `json:"stt,omitempty"`
	TTS       string            `json:"tts,omitempty"`
	Voice     string            `json:"voice,omitempty"`
	Calendars map[string]string `json:"calendars,omitempty"`
	Documents map[string]string `json:"documents,omitempty"`
	Writable  []string          `json:"writable,omitempty"`
}

var resourceCode = regexp.MustCompile("^[A-Za-z0-9_@.-]{1,180}$")

func (s Services) validNative(c Channel) bool {
	n := c.Native
	u, e := url.Parse(n.Socket)
	if c.Incoming != "" || c.Outgoing != "" || !core.Text(n.Secret, 512) || len(n.Secret) < 12 || e != nil || u.Scheme != "wss" || u.Hostname() == "" || u.RawQuery != "" || u.User != nil || u.Fragment != "" || u.RawPath != "" || strings.Contains(u.Path, "..") {
		return false
	}
	if c.Network != "feishu" && (n.Media || len(n.Documents) > 0 || len(n.Calendars) > 0 || len(n.Writable) > 0 || n.STT != "" || n.TTS != "") {
		return false
	}
	if n.STT != "" && (!n.Media || s.Media[n.STT].Kind != "stt") || n.TTS != "" && (!n.Media || s.Media[n.TTS].Kind != "tts" || !slices.Contains(s.Media[n.TTS].Voices, n.Voice)) {
		return false
	}
	if len(n.Documents)+len(n.Calendars) > 100 {
		return false
	}
	for _, items := range []map[string]string{n.Documents, n.Calendars} {
		for alias, id := range items {
			if !core.Text(alias, 48) || !resourceCode.MatchString(id) || strings.Contains(id, "..") || id == "." {
				return false
			}
		}
	}
	for _, key := range n.Writable {
		if n.Documents[key] == "" {
			return false
		}
	}
	return true
}

type Channel struct {
	Native       *NativeBot `json:"native,omitempty"`
	Name         string     `json:"name"`
	Network      string     `json:"network"`
	AppID        string     `json:"appId"`
	Tenant       string     `json:"tenant,omitempty"`
	SpaceID      int64      `json:"spaceId,omitempty"`
	Endpoint     string     `json:"endpoint"`
	Incoming     string     `json:"incomingKey"`
	Outgoing     string     `json:"outgoingKey"`
	Rooms        []string   `json:"rooms,omitempty"`
	AllowAnswers bool       `json:"allowAnswers,omitempty"`
	Departments  []string   `json:"departments,omitempty"`
	MinRole      string     `json:"minRole,omitempty"`
}

func (c Channel) InKey() []byte  { b, _ := Webhook{Key: c.Incoming}.Secret(); return b }
func (c Channel) OutKey() []byte { b, _ := Webhook{Key: c.Outgoing}.Secret(); return b }
func (c Channel) Allows(u core.Actor) bool {
	return u.Active && !u.MustChange && u.SpaceID == c.SpaceID && (c.MinRole == "" || u.Allows(c.MinRole)) && (u.Admin() || len(c.Departments) == 0 || slices.Contains(c.Departments, u.Dept))
}
func (s Services) validateChannels() error {
	invalid := errors.New("invalid or duplicate private robot binding")
	seen := map[string]bool{}
	keys := map[string]bool{}
	if len(s.Channels) > 64 {
		return invalid
	}
	for _, h := range s.Hooks {
		keys[h.Key] = true
	}
	for alias, c := range s.Channels {
		pair := c.Network + "/" + c.AppID
		if !providerAlias.MatchString(alias) || !core.Text(c.Name, 48) || !core.Text(c.AppID, 120) || c.SpaceID < 0 || c.SpaceID > 8 || !slices.Contains([]string{"feishu", "dingtalk", "wecom"}, c.Network) || c.Network != "wecom" && !core.Text(c.Tenant, 120) || c.MinRole != "" && !core.Level(c.MinRole) || !approvedEndpoint(c.Endpoint) || !strings.HasPrefix(c.Endpoint, "https://") || seen[pair] || c.Native != nil && (!s.validNative(c) || keys[c.Native.Secret]) || c.Native == nil && (len(c.InKey()) != 32 || len(c.OutKey()) != 32 || c.Incoming == c.Outgoing || keys[c.Incoming] || keys[c.Outgoing]) {
			return invalid
		}
		if len(c.Rooms) > 256 {
			return invalid
		}
		for i, room := range c.Rooms {
			if !core.Text(room, 120) || slices.Contains(c.Rooms[:i], room) {
				return invalid
			}
		}
		for _, d := range c.Departments {
			if !core.Text(d, 48) {
				return invalid
			}
		}
		if c.Native != nil {
			keys[c.Native.Secret] = true
		} else {
			keys[c.Incoming] = true
			keys[c.Outgoing] = true
		}
		seen[pair] = true
	}
	return nil
}
