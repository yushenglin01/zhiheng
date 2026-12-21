// Command stdio is a test-only WASI tool for the internal transport contract.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
)

type obj = map[string]any

func main() {
	in := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var req struct {
			ID     *int `json:"id"`
			Method string
			Params struct {
				ProtocolVersion string
				Name            string
				Arguments       struct {
					Actor, Department, Query string
					Count                    int
				}
			}
		}
		if json.Unmarshal(in.Bytes(), &req) != nil {
			return
		}
		if req.ID == nil {
			continue
		}
		out := obj{"jsonrpc": "2.0", "id": *req.ID}
		switch req.Method {
		case "initialize":
			out["result"] = obj{"protocolVersion": req.Params.ProtocolVersion, "capabilities": obj{"tools": obj{}}, "serverInfo": obj{"name": "local", "version": "1"}}
		case "tools/list":
			s := obj{"type": "string"}
			schema := obj{"type": "object", "properties": obj{"actor": s, "department": s, "query": s, "count": obj{"type": "integer"}}, "required": []string{"actor", "department", "query", "count"}}
			out["result"] = obj{"tools": []obj{{"name": "quota", "annotations": obj{"readOnlyHint": true, "openWorldHint": false}, "inputSchema": schema}}}
		case "tools/call":
			a := req.Params.Arguments
			if req.Params.Name != "quota" || a.Actor != "tool.tester" || a.Department != "华东运营" || a.Count != 2 || a.Query != "申请额度" || len(os.Environ()) > 0 {
				return
			}
			out["result"] = obj{"content": []obj{{"type": "text", "text": fmt.Sprintf("%s · %s · %d", a.Actor, a.Department, a.Count)}}, "structuredContent": obj{"count": a.Count, "status": "ok"}}
		case "ping":
			out["result"] = obj{}
		default:
			out["error"] = obj{"code": -32601, "message": "unavailable"}
		}
		if enc.Encode(out) != nil {
			return
		}
	}
}
