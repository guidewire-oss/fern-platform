package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	projectsApp "github.com/guidewire-oss/fern-platform/internal/domains/projects/application"
)

// Tool is one MCP tool. Each lives in its own file under internal/mcp/tools
// and is listed in tools.All().
type Tool struct {
	Name string
	// Register adds the tool by calling AddTool. It isn't given the SDK
	// server, so no tool can skip the checks AddTool makes.
	Register func(env *Env)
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
	Runs     RunLookup
	// RoleGroups are the configured role groups, which don't count as teams.
	RoleGroups projectsApp.RoleGroups
}

// Env is what a tool's Register function receives. It has no lookups: tools
// reach projects and runs through the Caller, which checks access.
type Env struct {
	Info ServerInfo
	// ToolNames lists every registered tool, in registration order.
	ToolNames []string

	server      *sdk.Server
	projects    ProjectLookup
	runs        RunLookup
	roleGroups  projectsApp.RoleGroups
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

func (r *Registry) registerAll(env *Env) {
	for _, t := range r.tools {
		t.Register(env)
	}
}

// AddTool adds a typed tool to the server. The handler gets the Caller, which
// is its only access to Fern data, and returns its output or an error. The
// error goes through MapError, so the client sees a stable code and internal
// details are logged instead of returned.
//
// It panics if t isn't marked read-only: every Fern tool is, and a mistake
// should stop the server from starting.
//
// Input is decoded and validated against the schema inferred from In before
// the handler runs, and Out becomes the tool's output schema and structured
// result (see the SDK's ToolHandlerFor).
func AddTool[In, Out any](env *Env, t *sdk.Tool, h func(ctx context.Context, caller *Caller, in In) (Out, error)) {
	if t.Annotations == nil || !t.Annotations.ReadOnlyHint {
		panic(fmt.Sprintf("mcp: tool %q is not marked read-only", t.Name))
	}
	sdk.AddTool(env.server, t, func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		var out Out
		caller, err := newCaller(ctx, env)
		if err == nil {
			out, err = h(ctx, caller, in)
		}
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
