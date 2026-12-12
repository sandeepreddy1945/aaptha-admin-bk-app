package main

import (
	"fmt"
	"log"
	"os"

	mcpserver "github.com/mark3labs/mcp-go/server"

	"github.com/aaptha-admin-bk-app/internal/logging"
)

func main() {
	if err := logging.Init(""); err != nil {
		log.New(os.Stderr, "", log.LstdFlags).Fatalf("initialize daily file logger: %v", err)
	}
	defer logging.Close()
	if err := run(); err != nil {
		logging.Errorf("MCP server stopped: %v", err)
		_ = logging.Close()
		os.Exit(1)
	}
}

// run serves an MCP server over stdio with no tools registered yet.
// Endpoints and service wiring are added here later.
func run() error {
	mcp := mcpserver.NewMCPServer("aaptha-admin-users", "1.0.0")
	logging.Infof("Aaptha Admin MCP server (placeholder, no tools) listening over stdio")
	if err := mcpserver.ServeStdio(mcp); err != nil {
		return fmt.Errorf("serve MCP over stdio: %w", err)
	}
	return nil
}
