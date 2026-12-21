// Package relay defines the authenticated interface between an enterprise IM
// gateway and Zhiheng. The caller retains its native vendor credentials.
package relay

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Card carries a protected platform link. The relay always sends it to
// Recipient privately. A forwarded card never grants access.
type Card struct {
	Kind       string     `json:"kind"`
	URL        string     `json:"url"`
	RunID      int64      `json:"runId"`
	Recipients int        `json:"recipients,omitempty"`
	Ticket     string     `json:"ticket,omitempty"`
	Choices    []string   `json:"choices,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}
type Decision struct {
	AppID    string `json:"appId"`
	Tenant   string `json:"tenant"`
	Sender   string `json:"sender"`
	Ticket   string `json:"ticket"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}
type Reply struct {
	Card      *Card           `json:"card,omitempty"`
	Network   string          `json:"network"`
	AppID     string          `json:"appId"`
	Workspace int64           `json:"workspaceId"`
	Recipient string          `json:"recipient"`
	Body      json.RawMessage `json:"body"`
}

func Prefix(space int64, alias string) string { return fmt.Sprintf("im-%d-%s-", space, alias) }
func signature(secret []byte, id, t string, data []byte) string {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(id + "." + t + "."))
	h.Write(data)
	return "v1," + base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// Headers is used by a trusted, on-premises receiver after validating the
// original vendor delivery. Pass a decoded 32-byte inbound key and raw UTF-8 JSON.
func Headers(secret []byte, space int64, alias string, body []byte) (http.Header, error) {
	if len(secret) != 32 || !json.Valid(body) || len(body) > 65536 {
		return nil, errors.New("invalid signed message")
	}
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		return nil, e
	}
	id := Prefix(space, alias) + hex.EncodeToString(b[:])
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Webhook-Id", id)
	h.Set("Webhook-Timestamp", stamp)
	h.Set("Webhook-Signature", signature(secret, id, stamp, body))
	return h, nil
}

var suffix = regexp.MustCompile("^[0-9a-f]{32}$")

func Valid(secret []byte, h http.Header, prefix string, body []byte, now time.Time) bool {
	if len(secret) != 32 || len(body) > 65536 || len(h.Values("Webhook-Id")) != 1 || len(h.Values("Webhook-Timestamp")) != 1 || len(h.Values("Webhook-Signature")) != 1 {
		return false
	}
	id, stamp := h.Get("Webhook-Id"), h.Get("Webhook-Timestamp")
	tail, ok := strings.CutPrefix(id, prefix)
	if !ok || !suffix.MatchString(tail) {
		return false
	}
	t, e := strconv.ParseInt(stamp, 10, 64)
	if e != nil || t < now.Unix()-300 || t > now.Unix()+300 {
		return false
	}
	return hmac.Equal([]byte(h.Get("Webhook-Signature")), []byte(signature(secret, id, stamp, body)))
}

// Decode authenticates the original body before decoding. Accept replies only
// for the expected application, tenant and single user. Persist webhook-id in
// the receiving system as an idempotency key before forwarding the message.
func Decode(secret []byte, space int64, network, app string, h http.Header, body []byte) (Reply, error) {
	var v Reply
	if !Valid(secret, h, "msg_", body, time.Now()) || json.Unmarshal(body, &v) != nil || v.AppID != app || v.Network != network || v.Workspace != space || v.Recipient == "" || len(v.Body) == 0 {
		return Reply{}, errors.New("invalid signed reply")
	}
	return v, nil
}
