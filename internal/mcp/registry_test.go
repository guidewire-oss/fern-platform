package mcp_test

import (
	"context"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"

	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

func noopTool(name string) mcp.Tool {
	return mcp.Tool{Name: name, Register: func(*mcp.Env) {}}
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

func TestNewServer_RequiresReadOnlyTools(t *testing.T) {
	no := false
	for name, annotations := range map[string]*sdk.ToolAnnotations{
		"no annotations": nil,
		"hint not set":   {DestructiveHint: &no},
	} {
		t.Run(name, func(t *testing.T) {
			writer := mcp.Tool{Name: "writer", Register: func(env *mcp.Env) {
				mcp.AddTool(env, &sdk.Tool{Name: "writer", Annotations: annotations},
					func(context.Context, *mcp.Caller, struct{}) (struct{}, error) { return struct{}{}, nil })
			}}
			assert.PanicsWithValue(t, `mcp: tool "writer" is not marked read-only`, func() {
				mcp.NewServer(mcp.Options{Enabled: true, Tools: mcp.NewRegistry(writer)})
			})
		})
	}
}
