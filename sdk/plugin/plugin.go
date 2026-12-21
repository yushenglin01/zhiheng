// Package plugin provides the minimal Go API for a single, sandboxed plugin
// invocation. A plugin needs only the Go standard library and this package.
package plugin

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
)

const Protocol = "zhiheng.plugin.v1"

type File struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}
type Request struct {
	Input    string `json:"input"`
	Files    []File `json:"files,omitempty"`
	Writable bool   `json:"writable,omitempty"`
}
type Result struct {
	Text  string `json:"text"`
	Files []File `json:"files,omitempty"`
}
type Info struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Protocol string `json:"protocol"`
}
type Handler func(Request) (Result, error)

func Main(name, version string, fn Handler) {
	if Serve(os.Stdin, os.Stdout, Info{name, version, Protocol}, fn) != nil {
		os.Exit(1)
	}
}
func Serve(in io.Reader, out io.Writer, info Info, fn Handler) error {
	if fn == nil || info.Name == "" || info.Version == "" || info.Protocol != Protocol {
		return errors.New("invalid plugin descriptor")
	}
	lines := bufio.NewScanner(in)
	lines.Buffer(make([]byte, 32<<10), 256<<10)
	enc := json.NewEncoder(out)
	ready := false
	for lines.Scan() {
		var req struct {
			ID      int             `json:"id"`
			JSONRPC string          `json:"jsonrpc"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if json.Unmarshal(lines.Bytes(), &req) != nil || req.JSONRPC != "2.0" || req.ID < 1 {
			return errors.New("invalid message")
		}
		res := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		switch {
		case req.Method == "initialize" && !ready:
			var p struct {
				Protocol string `json:"protocol"`
			}
			if json.Unmarshal(req.Params, &p) != nil || p.Protocol != Protocol {
				return errors.New("unsupported protocol")
			}
			res["result"] = info
			ready = true
		case req.Method == "plugin/run" && ready:
			var p Request
			if json.Unmarshal(req.Params, &p) != nil {
				return errors.New("invalid request")
			}
			v, e := fn(p)
			if e == nil {
				res["result"] = v
			} else {
				res["error"] = map[string]any{"code": -32000, "message": "plugin failed"}
			}
			return enc.Encode(res)
		default:
			return errors.New("unexpected method")
		}
		if e := enc.Encode(res); e != nil {
			return e
		}
	}
	return lines.Err()
}
