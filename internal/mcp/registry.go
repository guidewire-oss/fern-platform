package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Tool is one MCP tool. Each lives in its own file under internal/mcp/tools
// and is listed in tools.All().
type Tool struct {
	Name string
	// Register adds the tool to the SDK server. Implementations call
	// AddTool (not the SDK's AddTool directly) so errors are mapped the same
	// way for every tool.
	Register func(s *sdk.Server, env *Env)
}

// ServerInfo describes the running build.
type ServerInfo struct {
	Name    string
	Version string
	Commit  string
}

// Deps are the domain services tools may call. The MCP layer never touches
// the database directly; it goes through these, as REST and GraphQL do.
type Deps struct {
	Projects ProjectLookup
}

// Env is what a tool's Register function receives.
type Env struct {
	Deps
	Info ServerInfo
	// ToolNames lists every registered tool, in registration order.
	ToolNames []string

	logInternal func(tool string, err error)
}

// Registry holds the tools to expose, keyed by unique name.
type Registry struct {
	tools []Tool
}

// NewRegistry returns a registry of the given tools. It panics on an empty
// or duplicate name, or a nil Register: those are programming errors that
// should fail at startup, not on the first call.
func NewRegistry(tools ...Tool) *Registry {
	seen := make(map[string]bool, len(tools))
	for _, t := range tools {
		if t.Name == "" {
			panic("mcp: tool with empty name")
		}
		if t.Register == nil {
			panic(fmt.Sprintf("mcp: tool %q has no Register function", t.Name))
		}
		if seen[t.Name] {
			panic(fmt.Sprintf("mcp: duplicate tool name %q", t.Name))
		}
		seen[t.Name] = true
	}
	return &Registry{tools: append([]Tool(nil), tools...)}
}

// Names returns the tool names in registration order.
func (r *Registry) Names() []string {
	names := make([]string, len(r.tools))
	for i, t := range r.tools {
		names[i] = t.Name
	}
	return names
}

func (r *Registry) registerAll(s *sdk.Server, env *Env) {
	for _, t := range r.tools {
		t.Register(s, env)
	}
}

// AddTool adds a typed tool to s. The handler returns its output or an
// error; the error goes through MapError, so the client sees a stable code
// and internal details are logged instead of returned.
//
// Input is decoded and validated against the schema inferred from In before
// the handler runs, and Out becomes the tool's output schema and structured
// result (see the SDK's ToolHandlerFor).
func AddTool[In, Out any](s *sdk.Server, env *Env, t *sdk.Tool, h func(ctx context.Context, in In) (Out, error)) {
	sdk.AddTool(s, t, func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		out, err := h(ctx, in)
		if err == nil {
			return nil, out, nil
		}
		mapped, internal := MapError(err)
		if internal && env.logInternal != nil {
			env.logInternal(t.Name, err)
		}
		var zero Out
		return nil, zero, mapped
	})
}
