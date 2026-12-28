package tools_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/guidewire-oss/fern-platform/internal/mcp/tools"
)

func TestAll_RegistersEveryTool(t *testing.T) {
	// tools.All panics on a duplicate name, so building it is the check.
	assert.Equal(t, []string{"get_server_info"}, tools.All().Names())
}
