package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authApp "github.com/guidewire-oss/fern-platform/internal/domains/auth/application"
	authDomain "github.com/guidewire-oss/fern-platform/internal/domains/auth/domain"
	authInterfaces "github.com/guidewire-oss/fern-platform/internal/domains/auth/interfaces"
	projectsApp "github.com/guidewire-oss/fern-platform/internal/domains/projects/application"
	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
	"github.com/guidewire-oss/fern-platform/internal/mcp"
	"github.com/guidewire-oss/fern-platform/pkg/config"
	"github.com/guidewire-oss/fern-platform/pkg/logging"
)

// These tests run the real auth middleware in front of the real MCP endpoint
// and call it with the SDK's client. Only the identity provider, the user
// store and the project store are fakes.

// userTokens maps a bearer token to the user it belongs to.
var userTokens = map[string]*authDomain.User{
	"token-atlas":    {UserID: "ann", Role: authDomain.RoleUser, Groups: []authDomain.UserGroup{{GroupName: "/atlas"}, {GroupName: "users"}}},
	"token-borealis": {UserID: "bo", Role: authDomain.RoleUser, Groups: []authDomain.UserGroup{{GroupName: "borealis"}}},
	"token-admin":    {UserID: "root", Role: authDomain.RoleAdmin},
}

// serviceTokens maps a client-credentials token to its scopes.
var serviceTokens = map[string][]string{
	"svc-read":    {"fern-read"},
	"svc-manager": {"fern-manager"},
	"svc-admin":   {"fern-admin"},
}

type fakeIDP struct {
	authInterfaces.OAuthAdapterIface
}

func (fakeIDP) GetUserInfo(token string) (*authApp.UserInfo, error) {
	if u, ok := userTokens[token]; ok {
		return &authApp.UserInfo{Sub: u.UserID}, nil
	}
	return nil, errors.New("not a user token")
}

func (fakeIDP) GetTokenScopes(token string) ([]string, error) {
	if s, ok := serviceTokens[token]; ok {
		return s, nil
	}
	return nil, errors.New("inactive token")
}

type fakeSessions struct{ authInterfaces.AuthService }

func (fakeSessions) AuthenticateWithOAuth(_ context.Context, u authApp.UserInfo, _ authApp.TokenInfo, _, _ string) (*authApp.AuthenticateResult, error) {
	return &authApp.AuthenticateResult{Session: &authDomain.Session{SessionID: u.Sub}}, nil
}

func (fakeSessions) ValidateSession(_ context.Context, sid string) (*authDomain.Session, error) {
	for _, u := range userTokens {
		if u.UserID == sid {
			return &authDomain.Session{SessionID: sid, User: u}, nil
		}
	}
	return nil, errors.New("no session")
}

type probeInput struct {
	Project  string `json:"project,omitempty"`
	APIToken string `json:"api_token,omitempty"`
}

type probeOutput struct {
	Caller   string `json:"caller"`
	Resolved string `json:"resolved,omitempty"`
	All      bool   `json:"all"`
	Readable string `json:"readable"`
}

// probe lists the caller's projects, or resolves one if asked to.
var probe = mcp.Tool{Name: "probe", Register: func(env *mcp.Env) {
	mcp.AddTool(env, readOnlyTool("probe"), func(ctx context.Context, caller *mcp.Caller, in probeInput) (probeOutput, error) {
		out := probeOutput{Caller: caller.UserID()}
		if in.Project != "" {
			p, err := caller.ResolveProject(ctx, in.Project)
			if err != nil {
				return out, err
			}
			out.Resolved = string(p.ProjectID())
		}
		ids, all, err := caller.ReadableProjectIDs(ctx)
		if err != nil {
			return out, err
		}
		out.All = all
		var sorted []string
		for id := range ids {
			sorted = append(sorted, id)
		}
		slices.Sort(sorted)
		out.Readable = strings.Join(sorted, ",")
		return out, nil
	})
}}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startSecured(t *testing.T, projects mcp.ProjectLookup) (*httptest.Server, *lockedBuffer) {
	t.Helper()
	logger, err := logging.NewLogger(&config.LoggingConfig{Level: "debug", Format: "json"})
	require.NoError(t, err)
	logs := &lockedBuffer{}
	logger.SetOutput(logs)

	cfg := &config.AuthConfig{Enabled: true, OAuth: config.OAuthConfig{
		Enabled: true, AdminScopes: []string{"fern-admin"}, ManagerScopes: []string{"fern-manager"},
	}}
	auth := authInterfaces.NewAuthMiddlewareAdapter(fakeSessions{}, nil, fakeIDP{}, cfg, logger)
	srv := startServer(t, mcp.Options{
		Enabled: true,
		Info:    testInfo,
		Deps: mcp.Deps{Projects: projects, RoleGroups: projectsApp.RoleGroups{
			Admin: "fern-admin-all", Manager: "fern-manager-all", User: "users",
		}},
		Tools:  mcp.NewRegistry(probe),
		Logger: logger,
	}, auth.RequireAuth())
	return srv, logs
}

func twoTeams(t *testing.T) *fakeProjects {
	t.Helper()
	project := func(id, name, team string) *projectsDomain.Project {
		p, err := projectsDomain.NewProject(projectsDomain.ProjectID(id), name, projectsDomain.Team(team))
		require.NoError(t, err)
		return p
	}
	a, b := project("proj-a", "Checkout", "atlas"), project("proj-b", "Billing", "borealis")
	return &fakeProjects{
		byID:   map[string]*projectsDomain.Project{"proj-a": a, "proj-b": b},
		byName: map[string][]*projectsDomain.Project{"checkout": {a}, "billing": {b}},
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func connectAs(t *testing.T, srv *httptest.Server, token string) *sdk.ClientSession {
	t.Helper()
	session, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "0"}, nil).Connect(
		context.Background(),
		&sdk.StreamableClientTransport{Endpoint: srv.URL + mcp.Path, HTTPClient: &http.Client{Transport: bearer(token)}},
		nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func callProbe(t *testing.T, session *sdk.ClientSession, args map[string]any) (probeOutput, *sdk.CallToolResult) {
	t.Helper()
	res, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: "probe", Arguments: args})
	require.NoError(t, err)
	var out probeOutput
	if !res.IsError {
		require.NoError(t, json.Unmarshal([]byte(resultText(res)), &out))
	}
	return out, res
}

func TestAuthorization_WhatEachCallerReads(t *testing.T) {
	srv, _ := startSecured(t, twoTeams(t))
	tests := []struct {
		token, caller, readable string
		all                     bool
		resolves                []string
	}{
		{token: "token-atlas", caller: "ann", readable: "proj-a", resolves: []string{"proj-a", "checkout"}},
		{token: "token-borealis", caller: "bo", readable: "proj-b", resolves: []string{"proj-b", "billing"}},
		{token: "token-admin", caller: "root", all: true, resolves: []string{"proj-a", "checkout", "proj-b", "billing"}},
		{token: "svc-admin", caller: "service-account-admin", all: true, resolves: []string{"proj-a", "checkout", "proj-b", "billing"}},
		{token: "svc-manager", caller: "service-account-manager"},
		{token: "svc-read", caller: "service-account"},
	}
	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			session := connectAs(t, srv, tt.token)

			out, _ := callProbe(t, session, nil)
			assert.Equal(t, tt.caller, out.Caller)
			assert.Equal(t, tt.all, out.All)
			assert.Equal(t, tt.readable, out.Readable)

			for _, ref := range []string{"proj-a", "checkout", "proj-b", "billing"} {
				_, res := callProbe(t, session, map[string]any{"project": ref})
				if slices.Contains(tt.resolves, ref) {
					assert.False(t, res.IsError, ref)
				} else {
					assert.Equal(t, `not_found: no project with ID or name "`+ref+`"`, resultText(res))
				}
			}
		})
	}
}

func TestAuthorization_FailsClosed(t *testing.T) {
	projects := twoTeams(t)
	projects.listErr = errors.New("db down")
	srv, _ := startSecured(t, projects)

	_, res := callProbe(t, connectAs(t, srv, "token-atlas"), nil)
	assert.True(t, res.IsError)
	assert.Equal(t, "internal: internal error", resultText(res))
}

func TestAuthentication_BadCredentialsGet401(t *testing.T) {
	srv, _ := startSecured(t, twoTeams(t))
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		for _, accept := range []string{"", "text/event-stream", "application/json"} {
			for _, authorization := range []string{"", "Bearer nonsense", "Basic abc"} {
				req, err := http.NewRequest(method, srv.URL+mcp.Path, strings.NewReader(`{}`))
				require.NoError(t, err)
				if accept != "" {
					req.Header.Set("Accept", accept)
				}
				if authorization != "" {
					req.Header.Set("Authorization", authorization)
				}
				resp, err := noRedirect.Do(req)
				require.NoError(t, err)
				_ = resp.Body.Close()
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, "%s accept=%q auth=%q", method, accept, authorization)
			}
		}
	}
}

func auditEntries(t *testing.T, logs *lockedBuffer) []map[string]any {
	t.Helper()
	var entries []map[string]any
	for line := range strings.Lines(logs.String()) {
		var e map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &e))
		if e["msg"] == "mcp tool call" {
			entries = append(entries, e)
		}
	}
	return entries
}

func TestAudit_OneEntryPerCall(t *testing.T) {
	srv, logs := startSecured(t, twoTeams(t))
	session := connectAs(t, srv, "token-atlas")

	callProbe(t, session, map[string]any{"project": "proj-a", "api_token": "hunter2"})
	callProbe(t, session, map[string]any{"project": "proj-b"})
	_, _ = session.CallTool(context.Background(), &sdk.CallToolParams{Name: "probe", Arguments: map[string]any{"project": 7}})
	_, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: "nope"})
	require.Error(t, err)
	callProbe(t, connectAs(t, srv, "svc-admin"), nil)

	entries := auditEntries(t, logs)
	require.Len(t, entries, 5)
	var outcomes, users []any
	for _, e := range entries {
		outcomes = append(outcomes, e["outcome"])
		users = append(users, e["user_id"])
		assert.Contains(t, e, "duration_ms")
	}
	assert.Equal(t, []any{"ok", "not_found", "error", "rejected", "ok"}, outcomes)
	assert.Equal(t, []any{"ann", "ann", "ann", "ann", "service-account-admin"}, users)

	assert.Equal(t, "probe", entries[0]["tool"])
	assert.Equal(t, `{"api_token":"[redacted]","project":"proj-a"}`, entries[0]["arguments"])
	assert.Equal(t, false, entries[0]["service_account"])
	assert.Positive(t, entries[0]["result_bytes"])
	assert.Equal(t, "nope", entries[3]["tool"])
	assert.Equal(t, true, entries[4]["service_account"])
}

func TestAudit_NeverLogsCredentials(t *testing.T) {
	srv, logs := startSecured(t, twoTeams(t))
	callProbe(t, connectAs(t, srv, "token-atlas"), map[string]any{"api_token": "hunter2"})

	require.Len(t, auditEntries(t, logs), 1)
	assert.NotContains(t, logs.String(), "token-atlas")
	assert.NotContains(t, logs.String(), "hunter2")
}
