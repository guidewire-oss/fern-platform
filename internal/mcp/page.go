package mcp

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
)

const (
	// DefaultPageSize is used when a tool call gives no limit.
	DefaultPageSize = 50
	// MaxPageSize is the hard cap; larger limits are clamped to it.
	MaxPageSize = 200
	// MaxResponseBytes caps the serialized items in one page. Assistants pay
	// for every token they read, and some hosts reject large tool results.
	MaxResponseBytes = 64 * 1024

	cursorPrefix = "o1:"
	keysetPrefix = "k1:"
)

// PageInput is embedded in a tool's input struct to give it the standard
// cursor and limit arguments.
type PageInput struct {
	Cursor string `json:"cursor,omitempty" jsonschema:"opaque cursor from a previous page's next_cursor; omit for the first page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum items to return (default 50, max 200)"`
}

// Page is the standard paged result. A tool embeds or returns it with its
// own item type.
type Page[T any] struct {
	Items []T `json:"items"`
	// NextCursor is set when more items are available; pass it back as
	// cursor to get them.
	NextCursor string `json:"next_cursor,omitempty"`
	// Truncated is true when items were dropped to keep the response under
	// the size cap. NextCursor then resumes at the first dropped item, so
	// nothing is lost by following it.
	Truncated bool `json:"truncated,omitempty"`
}

// Window is a resolved page request: skip Offset items, return up to Limit.
type Window struct {
	Offset int
	Limit  int
}

// ResolvePage validates a PageInput and turns it into a Window. A limit of
// zero or less means the default; above MaxPageSize it is clamped.
func ResolvePage(in PageInput) (Window, error) {
	offset, err := decodeCursor(in.Cursor)
	if err != nil {
		return Window{}, err
	}
	limit := in.Limit
	switch {
	case limit <= 0:
		limit = DefaultPageSize
	case limit > MaxPageSize:
		limit = MaxPageSize
	}
	return Window{Offset: offset, Limit: limit}, nil
}

// FetchLimit is how many rows a tool should ask its service for: one more
// than the page size, so BuildPage can tell whether another page exists
// without a separate count query.
func (w Window) FetchLimit() int {
	return w.Limit + 1
}

// BuildPage turns the rows a tool fetched (up to w.FetchLimit()) into a
// Page, applying the page size and the response size cap.
func BuildPage[T any](w Window, rows []T) Page[T] {
	hasMore := len(rows) > w.Limit
	if hasMore {
		rows = rows[:w.Limit]
	}

	kept := capItems(rows, MaxResponseBytes)
	page := Page[T]{Items: kept}
	if page.Items == nil {
		page.Items = []T{}
	}

	switch {
	case len(kept) < len(rows):
		page.Truncated = true
		page.NextCursor = encodeCursor(w.Offset + len(kept))
	case hasMore:
		page.NextCursor = encodeCursor(w.Offset + len(rows))
	}
	return page
}

// capItems returns the longest prefix of items whose JSON encoding fits in
// maxBytes. It always keeps at least one item, so a single oversized row
// still makes progress; tools should truncate long fields inside a row.
func capItems[T any](items []T, maxBytes int) []T {
	total := 2 // the enclosing [ ]
	for i, item := range items {
		b, err := json.Marshal(item)
		if err != nil {
			// Keep the row so the SDK reports the encoding error. Stopping
			// before it would return a cursor that resumes here forever.
			return items[:i+1]
		}
		size := len(b)
		if i > 0 {
			size++ // comma
		}
		if total+size > maxBytes && i > 0 {
			return items[:i]
		}
		total += size
	}
	return items
}

// CapItems cuts items to what fits the response size cap, for a tool that
// returns a list without paging. truncated reports whether any were dropped.
func CapItems[T any](items []T) (kept []T, truncated bool) {
	kept = capItems(items, MaxResponseBytes)
	return kept, len(kept) < len(items)
}

// ResolveKeyset is ResolvePage for a service that pages by its own cursor
// rather than by offset. after is that cursor, empty for the first page.
func ResolveKeyset(in PageInput) (after string, limit int, err error) {
	if in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		if err != nil {
			return "", 0, InvalidArgument("invalid cursor")
		}
		s, ok := strings.CutPrefix(string(raw), keysetPrefix)
		if !ok || s == "" {
			return "", 0, InvalidArgument("invalid cursor")
		}
		after = s
	}
	w, err := ResolvePage(PageInput{Limit: in.Limit})
	return after, w.Limit, err
}

// BuildKeysetPage applies the response size cap to one page from a service
// that pages by cursor. cursors[i] is the service's cursor for items[i], and
// hasMore says whether the service has items after the last one.
func BuildKeysetPage[T any](items []T, cursors []string, hasMore bool) Page[T] {
	kept, truncated := CapItems(items)
	page := Page[T]{Items: kept, Truncated: truncated}
	if page.Items == nil {
		page.Items = []T{}
	}
	if (truncated || hasMore) && len(kept) > 0 {
		page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(keysetPrefix + cursors[len(kept)-1]))
	}
	return page
}

func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(cursorPrefix + strconv.Itoa(offset)))
}

func decodeCursor(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, InvalidArgument("invalid cursor")
	}
	s, ok := strings.CutPrefix(string(raw), cursorPrefix)
	if !ok {
		return 0, InvalidArgument("invalid cursor")
	}
	offset, err := strconv.Atoi(s)
	if err != nil || offset < 0 {
		return 0, InvalidArgument("invalid cursor")
	}
	return offset, nil
}
