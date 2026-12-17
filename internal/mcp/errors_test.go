package mcp_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
	testingApp "github.com/guidewire-oss/fern-platform/internal/domains/testing/application"
	testingDomain "github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

func TestMapError(t *testing.T) {
	cases := []struct {
		name         string
		err          error
		wantCode     mcp.ErrorCode
		wantMessage  string
		wantInternal bool
	}{
		{"project not found", projectsDomain.ErrProjectNotFound, mcp.CodeNotFound, "project not found", false},
		{"wrapped project not found", fmt.Errorf("lookup: %w", projectsDomain.ErrProjectNotFound), mcp.CodeNotFound, "project not found", false},
		{"testing domain not found", testingDomain.ErrNotFound, mcp.CodeNotFound, "resource not found", false},
		{"testing service not found", testingApp.ErrNotFound, mcp.CodeNotFound, "resource not found", false},
		{"forbidden", fmt.Errorf("project x: %w", mcp.ErrForbidden), mcp.CodeForbidden, "access denied", false},
		{"tool error passes through", mcp.InvalidArgument("bad %s", "limit"), mcp.CodeInvalidArgument, "bad limit", false},
		{"wrapped tool error passes through", fmt.Errorf("ctx: %w", mcp.NotFound("no run %d", 7)), mcp.CodeNotFound, "no run 7", false},
		{"unknown error is hidden", errors.New(`pq: relation "spec_runs" does not exist`), mcp.CodeInternal, "internal error", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, internal := mcp.MapError(tc.err)

			assert.Equal(t, tc.wantCode, got.Code)
			assert.Equal(t, tc.wantMessage, got.Message)
			assert.Equal(t, tc.wantInternal, internal)
			assert.Equal(t, string(tc.wantCode)+": "+tc.wantMessage, got.Error())
		})
	}
}

func TestMapError_Nil(t *testing.T) {
	got, internal := mcp.MapError(nil)
	assert.Nil(t, got)
	assert.False(t, internal)
}
