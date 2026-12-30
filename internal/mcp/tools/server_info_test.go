package tools_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/guidewire-oss/fern-platform/internal/mcp/tools"
)

func TestAll_RegistersEveryTool(t *testing.T) {
	// tools.All panics on a duplicate name, so building it is the check.
	assert.Equal(t, []string{"get_server_info", "list_projects", "list_test_runs", "get_test_run"}, tools.All().Names())
}
