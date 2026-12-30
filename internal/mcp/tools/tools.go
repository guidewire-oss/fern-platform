// Package tools holds Fern's MCP tools, one per file. To add a tool, write
// a constructor returning mcp.Tool in its own file and list it in All.
package tools

import "github.com/guidewire-oss/fern-platform/internal/mcp"

// All returns every tool, in the order clients will list them.
func All() *mcp.Registry {
	return mcp.NewRegistry(
		ServerInfo(),
		ListProjects(),
		ListTestRuns(),
		GetTestRun(),
	)
}
