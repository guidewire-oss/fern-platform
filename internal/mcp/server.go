// Package mcp is Fern's Model Context Protocol adapter: an inbound adapter
// next to REST (internal/api) and GraphQL (internal/reporter/graphql) that
// exposes read-only test intelligence to MCP hosts such as Claude Code,
// Cursor or Copilot.
//
// The transport is the SDK's streamable HTTP handler, mounted at /mcp,
// stateless and with JSON responses. Tools live one per file in
// internal/mcp/tools and use the helpers here for pagination, size limits,
// error mapping, project lookup and access checks.
package mcp

import (
	"net/http"

	"github.com/gin-gonic/gin"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/guidewire-oss/fern-platform/pkg/logging"
)

// Path is where the MCP endpoint is mounted.
const Path = "/mcp"

const instructions = "Read-only access to Fern test results. Start with list_projects " +
	"to find a project, then list_test_runs to find its runs. List results are paged; " +
	"pass next_cursor back as cursor to continue. An error starting with not_found, " +
	"invalid_argument or forbidden describes a problem with the request."

// Options configures the MCP endpoint.
type Options struct {
	// Enabled is the FERN_MCP_ENABLED flag. When false, NewHandler answers
	// 404 and Mount registers nothing.
	Enabled bool
	Info    ServerInfo
	Deps    Deps
	Tools   *Registry
	// Logger receives the audit log and the internal errors that MapError
	// hid from the client. Optional.
	Logger *logging.Logger
}

// NewServer builds the SDK server with every tool in opts.Tools registered.
func NewServer(opts Options) *sdk.Server {
	tools := opts.Tools
	if tools == nil {
		tools = NewRegistry()
	}
	s := sdk.NewServer(&sdk.Implementation{
		Name:    opts.Info.Name,
		Version: opts.Info.Version,
	}, &sdk.ServerOptions{Instructions: instructions})
	env := &Env{
		Info:       opts.Info,
		ToolNames:  tools.Names(),
		server:     s,
		projects:   opts.Deps.Projects,
		runs:       opts.Deps.Runs,
		roleGroups: opts.Deps.RoleGroups,
	}
	if opts.Logger != nil {
		env.logInternal = func(tool string, err error) {
			opts.Logger.WithError(err).WithField("tool", tool).Error("mcp tool failed")
		}
		s.AddReceivingMiddleware(auditToolCalls(opts.Logger))
	}
	tools.registerAll(env)
	return s
}

// NewHandler returns the http.Handler for /mcp. When opts.Enabled is false
// it answers every request with 404 and builds no server, so the flag holds
// even if a caller mounts the handler without checking it. When enabled it
// answers 401 unless Mount identified the user.
func NewHandler(opts Options) http.Handler {
	if !opts.Enabled {
		return http.NotFoundHandler()
	}
	s := NewServer(opts)
	return requireIdentity(sdk.NewStreamableHTTPHandler(
		func(*http.Request) *sdk.Server { return s },
		&sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true},
	))
}

// Mount registers /mcp on r when opts.Enabled is true, behind auth. auth may
// be nil if middleware on r already sets the user; requests without a user
// get 401 either way. It reports whether it mounted.
//
// When disabled nothing is registered; internal/web reserves /mcp so the
// SPA's catch-all answers 404 rather than index.html.
func Mount(r gin.IRoutes, opts Options, auth gin.HandlerFunc) bool {
	if !opts.Enabled {
		return false
	}
	handlers := []gin.HandlerFunc{}
	if auth != nil {
		handlers = append(handlers, auth)
	}
	handlers = append(handlers, identify, gin.WrapH(NewHandler(opts)))
	r.Any(Path, handlers...)
	return true
}
