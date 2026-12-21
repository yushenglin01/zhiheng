package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"time"
	"zhiheng/sdk/delegation"
)

func acceptProof(ctx context.Context, secret, raw, login, dept, query string) bool {
	seed := sha256.Sum256([]byte(secret + "qa-delegation"))
	pub := ed25519.NewKeyFromSeed(seed[:]).Public().(ed25519.PublicKey)
	c, e := delegation.Verify(pub, raw, "office", 0, time.Now())
	if e != nil || c.Scope != "department" || !c.Matches("ticket_status", login, dept, map[string]any{"query": query, "actor": login, "department": dept}) {
		return false
	}
	// Host app belongs to the synthetic test network.
	consume := func(token string) int {
		b, _ := json.Marshal(map[string]string{"token": token})
		req, e := http.NewRequestWithContext(ctx, "POST", "http://app:8080/api/mcp/consume/office", bytes.NewReader(b))
		if e != nil {
			return 0
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secret)
		client := http.Client{Timeout: 4 * time.Second}
		resp, e := client.Do(req)
		if e != nil {
			return 0
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if query == "工单 718" {
		time.Sleep(2400 * time.Millisecond)
		return consume(raw) == 200
	}
	return consume(raw+"x") == 403 && consume(raw) == 200 && consume(raw) == 403
}
