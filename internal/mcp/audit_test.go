package mcp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

func TestAuditArguments(t *testing.T) {
	long := strings.Repeat("é", 300)
	tests := map[string]struct{ in, want string }{
		"plain":       {`{"project":"checkout","limit":5}`, `{"limit":5,"project":"checkout"}`},
		"none":        {``, `{}`},
		"not JSON":    {`{"token":"abc`, `[invalid JSON]`},
		"secret name": {`{"apiKey":"abc","Password":"abc","project":"p"}`, `{"Password":"[redacted]","apiKey":"[redacted]","project":"p"}`},
		"nested secret": {
			`{"filters":[{"access_token":{"value":"abc"}}]}`,
			`{"filters":[{"access_token":"[redacted]"}]}`,
		},
		"long value": {`{"q":"` + long + `"}`, `{"q":"` + long[:200*len("é")] + `..."}`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, mcp.AuditArguments(json.RawMessage(tt.in)))
		})
	}
}

func TestAuditArguments_TotalIsBounded(t *testing.T) {
	in, err := json.Marshal(map[string]any{"ids": strings.Split(strings.Repeat("proj,", 5000), ",")})
	assert.NoError(t, err)
	assert.Len(t, mcp.AuditArguments(in), 2000+len("..."))
}
