package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAPICoversTokenMethods(t *testing.T) {
	doc := openSpecification("/api/w/1", false, true)
	raw, e := json.Marshal(doc)
	if e != nil || strings.Contains(string(raw), "zhp_") || strings.Contains(string(raw), "/system/") {
		t.Fatal(e)
	}
	paths := doc["paths"].(obj)
	for key, scope := range tokenMethods {
		if strings.HasPrefix(key, "GET /.well-known/") {
			continue
		}
		method, path, _ := strings.Cut(key, " ")
		pattern := strings.ReplaceAll(strings.TrimPrefix(path, "/api"), ":id", "{id}")
		if paths[pattern] == nil {
			t.Fatal(key)
		}
		op := paths[pattern].(obj)[strings.ToLower(method)].(obj)
		if op["x-scope"] != scope {
			t.Fatal(key)
		}
	}
	if openSpecification("/api", false, false)["paths"].(obj)["/a2a"] != nil {
		t.Fatal("disabled feature")
	}
}
