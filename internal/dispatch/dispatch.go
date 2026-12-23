// Package dispatch implements signed delivery to registered intranet services.
package dispatch

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"strconv"
	"time"
	"zhiheng/internal/netpolicy"
)

func Signature(secret []byte, id, stamp string, body []byte) string {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(id + "." + stamp + "."))
	h.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(h.Sum(nil))
}

var client = netpolicy.ServiceClient(8 * time.Second)

// The receiver is never trusted to return displayable text or a new address.
func Send(ctx context.Context, endpoint string, secret []byte, id string, body []byte) int {
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if e != nil {
		return 0
	}
	t := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Webhook-Id", id)
	req.Header.Set("Webhook-Timestamp", t)
	req.Header.Set("Webhook-Signature", Signature(secret, id, t, body))
	resp, e := client.Do(req)
	if e != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode
}
func Outcome(code, attempt int) (string, time.Duration) {
	if code >= 200 && code < 300 {
		return "delivered", 0
	}
	gaps := [...]time.Duration{3 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}
	if attempt > 0 && attempt <= len(gaps) && (code == 0 || code == 408 || code == 429 || code >= 500) {
		return "queued", gaps[attempt-1]
	}
	return "failed", 0
}
