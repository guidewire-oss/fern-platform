package mcp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authDomain "github.com/guidewire-oss/fern-platform/internal/domains/auth/domain"
	"github.com/guidewire-oss/fern-platform/internal/mcp"
	"github.com/guidewire-oss/fern-platform/internal/mcp/tools"
)

var testInfo = mcp.ServerInfo{Name: "fern-platform", Version: "1.2.3", Commit: "abc123"}

// startServer mounts the MCP endpoint on a gin engine, as main.go does, and
// serves it over real HTTP.
func startServer(t *testing.T, opts mcp.Options, auth gin.HandlerFunc) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	mcp.Mount(r, opts, auth)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// asAdmin stands in for the auth middleware.
func asAdmin(c *gin.Context) {
	c.Set("user", &authDomain.User{UserID: "admin", Role: authDomain.RoleAdmin})
}

func connect(t *testing.T, srv *httptest.Server) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: srv.URL + mcp.Path}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func toolNames(t *testing.T, session *sdk.ClientSession) []string {
	t.Helper()
	res, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	names := make([]string, len(res.Tools))
	for i, tool := range res.Tools {
		names[i] = tool.Name
	}
	return names
}

func readOnlyTool(name string) *sdk.Tool {
	return &sdk.Tool{Name: name, Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}}
}

func resultText(res *sdk.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func TestServer_GetServerInfoEndToEnd(t *testing.T) {
	srv := startServer(t, mcp.Options{Enabled: true, Info: testInfo, Tools: mcp.NewRegistry(tools.ServerInfo())}, asAdmin)
	session := connect(t, srv)

	assert.Equal(t, []string{"get_server_info"}, toolNames(t, session))

	res, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: "get_server_info"})
	require.NoError(t, err)
	require.False(t, res.IsError, resultText(res))

	assert.JSONEq(t,
		`{"name":"fern-platform","version":"1.2.3","commit":"abc123","tools":["get_server_info"]}`,
		resultText(res))
	assert.Equal(t, "fern-platform", session.InitializeResult().ServerInfo.Name)
	assert.Equal(t, "1.2.3", session.InitializeResult().ServerInfo.Version)
}

func TestServer_ToolErrorsAreMapped(t *testing.T) {
	failing := func(name string, err error) mcp.Tool {
		return mcp.Tool{Name: name, Register: func(env *mcp.Env) {
			mcp.AddTool(env, readOnlyTool(name), func(context.Context, *mcp.Caller, struct{}) (struct{}, error) {
				return struct{}{}, err
			})
		}}
	}
	srv := startServer(t, mcp.Options{
		Enabled: true,
		Info:    testInfo,
		Tools: mcp.NewRegistry(
			failing("leaky", errors.New("pq: password authentication failed for user fern")),
			failing("missing", mcp.NotFound("no run 42")),
		),
	}, asAdmin)
	session := connect(t, srv)

	res, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: "leaky"})
	require.NoError(t, err, "a tool failure is a tool result, not a protocol error")
	assert.True(t, res.IsError)
	assert.Equal(t, "internal: internal error", resultText(res))

	res, err = session.CallTool(context.Background(), &sdk.CallToolParams{Name: "missing"})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Equal(t, "not_found: no run 42", resultText(res))
}

func TestServer_AuthRunsBeforeMCP(t *testing.T) {
	deny := func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }
	srv := startServer(t, mcp.Options{Enabled: true, Info: testInfo, Tools: tools.All()}, deny)

	resp, err := http.Post(srv.URL+mcp.Path, "application/json", strings.NewReader(`{}`))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestServer_RejectsRequestsWithoutAUser(t *testing.T) {
	passThrough := func(c *gin.Context) { c.Next() }
	nilUser := func(c *gin.Context) { c.Set("user", (*authDomain.User)(nil)) }
	for name, auth := range map[string]gin.HandlerFunc{"no auth": nil, "auth set no user": passThrough, "nil user": nilUser} {
		t.Run(name, func(t *testing.T) {
			srv := startServer(t, mcp.Options{Enabled: true, Info: testInfo, Tools: tools.All()}, auth)
			for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
				req, err := http.NewRequest(method, srv.URL+mcp.Path, strings.NewReader(`{}`))
				require.NoError(t, err)
				resp, err := http.DefaultClient.Do(req)
				require.NoError(t, err)
				_ = resp.Body.Close()
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, method)
			}
		})
	}
}

func TestServer_Disabled(t *testing.T) {
	opts := mcp.Options{Enabled: false, Info: testInfo, Tools: tools.All()}

	t.Run("Mount registers nothing", func(t *testing.T) {
		r := gin.New()
		assert.False(t, mcp.Mount(r, opts, nil))
		assert.Empty(t, r.Routes())
	})

	t.Run("the handler itself answers 404", func(t *testing.T) {
		h := mcp.NewHandler(opts)
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, mcp.Path, strings.NewReader(`{}`)))
			assert.Equal(t, http.StatusNotFound, w.Code, method)
		}
	})
}
