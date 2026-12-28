package tools

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

// ServerInfoOutput is the result of get_server_info.
type ServerInfoOutput struct {
	Name    string   `json:"name" jsonschema:"server name"`
	Version string   `json:"version" jsonschema:"server version"`
	Commit  string   `json:"commit,omitempty" jsonschema:"source commit the server was built from, if known"`
	Tools   []string `json:"tools" jsonschema:"names of the tools this server offers"`
}

// ServerInfo is the get_server_info tool. It touches no data, so it is the
// quickest way to check that a host can reach and call the server.
func ServerInfo() mcp.Tool {
	const name = "get_server_info"
	return mcp.Tool{
		Name: name,
		Register: func(s *sdk.Server, env *mcp.Env) {
			mcp.AddTool(s, env, &sdk.Tool{
				Name:        name,
				Description: "Return the Fern server's name, version and the tools it offers.",
				Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
			}, func(context.Context, struct{}) (ServerInfoOutput, error) {
				return ServerInfoOutput{
					Name:    env.Info.Name,
					Version: env.Info.Version,
					Commit:  env.Info.Commit,
					Tools:   append([]string(nil), env.ToolNames...),
				}, nil
			})
		},
	}
}
