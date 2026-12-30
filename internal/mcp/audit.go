package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/guidewire-oss/fern-platform/pkg/logging"
)

const (
	redacted = "[redacted]"
	// maxAuditValue bounds one logged string, and maxAuditArguments all of a
	// call's arguments together, in characters.
	maxAuditValue     = 200
	maxAuditArguments = 2000
)

var secretName = regexp.MustCompile(`(?i)token|secret|passw|authorization|api[-_]?key|cookie|credential`)

// auditToolCalls logs one entry per tool call. It is SDK middleware rather
// than part of AddTool so that calls the SDK rejects, for an unknown tool or
// invalid arguments, are logged too.
func auditToolCalls(logger *logging.Logger) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			start := time.Now()
			res, err := next(ctx, method, req)

			outcome, size := callOutcome(res, err)
			fields := map[string]any{
				"outcome":      outcome,
				"duration_ms":  time.Since(start).Milliseconds(),
				"result_bytes": size,
			}
			if id, ok := identityFrom(ctx); ok {
				fields["user_id"] = id.user.UserID
				fields["service_account"] = id.serviceAccount
			}
			if params, ok := req.GetParams().(*sdk.CallToolParamsRaw); ok && params != nil {
				fields["tool"] = truncate(params.Name, maxAuditValue)
				fields["arguments"] = auditArguments(params.Arguments)
			}
			logger.WithFields(fields).Info("mcp tool call")
			return res, err
		}
	}
}

// callOutcome returns "ok", the tool's error code, "error" for a tool error
// without one, or "rejected" when the call failed at the protocol level. size
// is the length of the text returned.
func callOutcome(res sdk.Result, err error) (outcome string, size int) {
	if err != nil {
		return "rejected", 0
	}
	result, ok := res.(*sdk.CallToolResult)
	if !ok || result == nil {
		return "ok", 0
	}
	var first string
	for _, c := range result.Content {
		if text, ok := c.(*sdk.TextContent); ok {
			if size == 0 {
				first = text.Text
			}
			size += len(text.Text)
		}
	}
	if !result.IsError {
		return "ok", size
	}
	code, _, _ := strings.Cut(first, ":")
	switch ErrorCode(code) {
	case CodeNotFound, CodeInvalidArgument, CodeForbidden, CodeInternal:
		return code, size
	}
	return "error", size
}

// auditArguments renders arguments for the log: values whose name suggests a
// secret are redacted and long ones cut.
func auditArguments(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return "[invalid JSON]"
	}
	out, err := json.Marshal(sanitize(v))
	if err != nil {
		return "[invalid JSON]"
	}
	return truncate(string(out), maxAuditArguments)
}

func sanitize(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, value := range v {
			if secretName.MatchString(name) {
				out[truncate(name, maxAuditValue)] = redacted
			} else {
				out[truncate(name, maxAuditValue)] = sanitize(value)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, value := range v {
			out[i] = sanitize(value)
		}
		return out
	case string:
		return truncate(v, maxAuditValue)
	}
	return v
}

func truncate(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "..."
}
