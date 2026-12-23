package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type updatePolicy struct {
	Origin    string `json:"origin"`
	PublicKey string `json:"publicKey"`
	Automatic bool   `json:"automatic"`
}
type updateManifest struct {
	Version   string `json:"version"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

var invalidUpdate = errors.New("无法验证内网更新，继续保留原安装")

func versionParts(raw string) []int {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, part := range parts {
		n, e := strconv.ParseUint(part, 10, 24)
		if e != nil || strconv.FormatUint(n, 10) != part {
			return nil
		}
		out[i] = int(n)
	}
	return out
}
func validDocument(raw []byte, value any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return json.Valid(raw) && d.Decode(value) == nil
}
func (m updateManifest) message() []byte {
	return m.messageFor("linux/amd64")
}
func (m updateManifest) messageFor(target string) []byte {
	return []byte(fmt.Sprintf("%s\n%s\n%s\n%d\n%s\n", product, target, m.Version, m.Size, m.SHA256))
}
func (m updateManifest) verify(public string) bool {
	return m.verifyFor(public, "linux/amd64", 64<<20)
}
func (m updateManifest) verifyFor(public, target string, max int64) bool {
	sig, e := base64.StdEncoding.DecodeString(m.Signature)
	if e != nil {
		return false
	}
	key, e := base64.StdEncoding.DecodeString(public)
	if e != nil || len(key) != ed25519.PublicKeySize || m.Size <= 0 || m.Size > max || versionParts(m.Version) == nil {
		return false
	}
	sum, e := hex.DecodeString(m.SHA256)
	return e == nil && len(sum) == 32 && ed25519.Verify(key, m.messageFor(target), sig)
}
func fetchUpdate(ctx context.Context, c *http.Client, url string, max int64) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return nil, invalidUpdate
	}
	res, e := c.Do(req)
	if e != nil {
		return nil, invalidUpdate
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > max {
		return nil, invalidUpdate
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, max+1))
	if e != nil || int64(len(raw)) > max {
		return nil, invalidUpdate
	}
	return raw, nil
}
