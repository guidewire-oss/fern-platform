package mcp

import (
	"errors"
	"fmt"

	projectsDomain "github.com/guidewire-oss/fern-platform/internal/domains/projects/domain"
	testingDomain "github.com/guidewire-oss/fern-platform/internal/domains/testing/domain"
)

// ErrorCode is the stable, machine-readable part of a tool error. The model
// reading the result can branch on it; the message is for people.
type ErrorCode string

const (
	CodeNotFound        ErrorCode = "not_found"
	CodeInvalidArgument ErrorCode = "invalid_argument"
	CodeForbidden       ErrorCode = "forbidden"
	CodeInternal        ErrorCode = "internal"
)

// ErrForbidden is returned when the caller may not see the resource. Tools
// should return it (or wrap it) rather than inventing their own message, so
// "forbidden" reads the same everywhere.
var ErrForbidden = errors.New("access denied")

// ToolError is the error every tool returns to the client. Its Error() text
// is what the SDK puts in the result's content, with isError set.
type ToolError struct {
	Code    ErrorCode
	Message string
}

func (e *ToolError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// InvalidArgument builds an invalid_argument error with a formatted message.
// Use it for input that fails validation the JSON schema can't express.
func InvalidArgument(format string, args ...any) *ToolError {
	return &ToolError{Code: CodeInvalidArgument, Message: fmt.Sprintf(format, args...)}
}

// NotFound builds a not_found error with a formatted message.
func NotFound(format string, args ...any) *ToolError {
	return &ToolError{Code: CodeNotFound, Message: fmt.Sprintf(format, args...)}
}

// MapError turns any error from a domain service into a ToolError.
//
// Known domain errors get their code and a fixed message. Anything else
// becomes "internal" with a generic message, so database or driver details
// never reach the client; internal reports whether that happened, so the
// caller can log the original. A nil error maps to nil.
func MapError(err error) (mapped *ToolError, internal bool) {
	if err == nil {
		return nil, false
	}

	var te *ToolError
	if errors.As(err, &te) {
		return te, false
	}

	switch {
	case errors.Is(err, projectsDomain.ErrProjectNotFound):
		return NotFound("project not found"), false
	case errors.Is(err, testingDomain.ErrNotFound):
		return NotFound("resource not found"), false
	case errors.Is(err, testingDomain.ErrInvalidCursor):
		return InvalidArgument("invalid cursor"), false
	case errors.Is(err, ErrForbidden):
		return &ToolError{Code: CodeForbidden, Message: ErrForbidden.Error()}, false
	}

	return &ToolError{Code: CodeInternal, Message: "internal error"}, true
}
