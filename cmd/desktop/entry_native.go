//go:build darwin || windows

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"syscall"

	"zhiheng/internal/extensions"
)

// Only the bundled desktop main process launches this helper. The connection
// picker and the remote web app never receive a backend configuration.
func main() {
	if os.Geteuid() == 0 {
		os.Exit(1)
	}
	if len(os.Args) == 4 && (os.Args[1] == "mcp-stdio" || os.Args[1] == "extension-stdio") {
		if extensions.Stdio(os.Args[2], os.Args[3]) != nil {
			os.Exit(1)
		}
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := hostCommand(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"error": err.Error()})
		os.Exit(1)
	}
}
