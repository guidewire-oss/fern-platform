package mcp_test

import (
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"

	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

func noopTool(name string) mcp.Tool {
	return mcp.Tool{Name: name, Register: func(*sdk.Server, *mcp.Env) {}}
}

func TestNewRegistry_KeepsOrder(t *testing.T) {
	r := mcp.NewRegistry(noopTool("b"), noopTool("a"), noopTool("c"))
	assert.Equal(t, []string{"b", "a", "c"}, r.Names())
}

func TestNewRegistry_RejectsBadTools(t *testing.T) {
	assert.PanicsWithValue(t, `mcp: duplicate tool name "a"`, func() {
		mcp.NewRegistry(noopTool("a"), noopTool("a"))
	})
	assert.PanicsWithValue(t, "mcp: tool with empty name", func() {
		mcp.NewRegistry(noopTool(""))
	})
	assert.PanicsWithValue(t, `mcp: tool "x" has no Register function`, func() {
		mcp.NewRegistry(mcp.Tool{Name: "x"})
	})
}
