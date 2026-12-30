package mcp_test

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/guidewire-oss/fern-platform/internal/mcp"
)

func TestResolvePage_Limits(t *testing.T) {
	cases := []struct {
		limit, want int
	}{
		{0, mcp.DefaultPageSize},
		{-5, mcp.DefaultPageSize},
		{10, 10},
		{mcp.MaxPageSize, mcp.MaxPageSize},
		{mcp.MaxPageSize + 1, mcp.MaxPageSize},
		{100000, mcp.MaxPageSize},
	}
	for _, tc := range cases {
		w, err := mcp.ResolvePage(mcp.PageInput{Limit: tc.limit})
		require.NoError(t, err)
		assert.Equal(t, tc.want, w.Limit, "limit %d", tc.limit)
		assert.Equal(t, 0, w.Offset)
		assert.Equal(t, tc.want+1, w.FetchLimit())
	}
}

func TestResolvePage_InvalidCursor(t *testing.T) {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, cursor := range []string{
		"not base64!",
		enc("12"),     // missing prefix
		enc("o1:abc"), // not a number
		enc("o1:-3"),  // negative
		enc("o2:10"),  // unknown version
	} {
		_, err := mcp.ResolvePage(mcp.PageInput{Cursor: cursor})
		var te *mcp.ToolError
		require.ErrorAs(t, err, &te, "cursor %q", cursor)
		assert.Equal(t, mcp.CodeInvalidArgument, te.Code)
	}
}

func TestBuildPage_WalksAllItems(t *testing.T) {
	all := make([]int, 25)
	for i := range all {
		all[i] = i
	}

	// Simulate a tool fetching w.FetchLimit() rows at w.Offset each call.
	var got []int
	in := mcp.PageInput{Limit: 10}
	pages := 0
	for {
		w, err := mcp.ResolvePage(in)
		require.NoError(t, err)
		end := min(w.Offset+w.FetchLimit(), len(all))
		page := mcp.BuildPage(w, all[w.Offset:end])
		got = append(got, page.Items...)
		pages++
		assert.False(t, page.Truncated)
		if page.NextCursor == "" {
			break
		}
		in.Cursor = page.NextCursor
		require.Less(t, pages, 10, "pagination did not terminate")
	}

	assert.Equal(t, all, got)
	assert.Equal(t, 3, pages)
}

func TestBuildPage_EmptyHasItemsArray(t *testing.T) {
	page := mcp.BuildPage[string](mcp.Window{Limit: 10}, nil)

	b, err := json.Marshal(page)
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[]}`, string(b))
}

func TestBuildPage_SizeCapTruncatesAndResumes(t *testing.T) {
	// Each item is ~10 KiB, so only a few fit under the cap.
	big := strings.Repeat("x", 10*1024)
	rows := make([]string, 20)
	for i := range rows {
		rows[i] = big
	}
	w, err := mcp.ResolvePage(mcp.PageInput{Limit: 50})
	require.NoError(t, err)

	page := mcp.BuildPage(w, rows)

	assert.True(t, page.Truncated)
	assert.Less(t, len(page.Items), len(rows))
	b, err := json.Marshal(page.Items)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(b), mcp.MaxResponseBytes)

	// The cursor resumes at the first dropped item.
	next, err := mcp.ResolvePage(mcp.PageInput{Cursor: page.NextCursor})
	require.NoError(t, err)
	assert.Equal(t, len(page.Items), next.Offset)
}

// An unencodable row must stay in the page so the encoding error surfaces.
// Dropping it would return a cursor that resumes at the same row forever.
func TestBuildPage_KeepsUnencodableRow(t *testing.T) {
	for _, rows := range [][]float64{
		{math.NaN(), 1, 2},
		{1, math.NaN(), 2},
	} {
		page := mcp.BuildPage(mcp.Window{Limit: 10}, rows)

		_, err := json.Marshal(page)
		require.Error(t, err, "rows %v", rows)
	}
}

func TestBuildPage_KeepsOneOversizedItem(t *testing.T) {
	huge := strings.Repeat("y", mcp.MaxResponseBytes*2)
	page := mcp.BuildPage(mcp.Window{Limit: 10}, []string{huge, "next"})

	require.Len(t, page.Items, 1, "a single oversized row must still make progress")
	assert.True(t, page.Truncated)
	next, err := mcp.ResolvePage(mcp.PageInput{Cursor: page.NextCursor})
	require.NoError(t, err)
	assert.Equal(t, 1, next.Offset)
}

func TestKeysetPage_RoundTrip(t *testing.T) {
	page := mcp.BuildKeysetPage([]string{"a", "b"}, []string{"c1", "c2"}, true)
	assert.Equal(t, []string{"a", "b"}, page.Items)
	assert.False(t, page.Truncated)

	after, limit, err := mcp.ResolveKeyset(mcp.PageInput{Cursor: page.NextCursor, Limit: 7})
	require.NoError(t, err)
	assert.Equal(t, "c2", after)
	assert.Equal(t, 7, limit)
}

func TestKeysetPage_LastPageHasNoCursor(t *testing.T) {
	assert.Empty(t, mcp.BuildKeysetPage([]string{"a"}, []string{"c1"}, false).NextCursor)

	empty := mcp.BuildKeysetPage[string](nil, nil, false)
	assert.NotNil(t, empty.Items)
	assert.Empty(t, empty.NextCursor)
}

func TestKeysetPage_SizeCapResumesAtFirstDropped(t *testing.T) {
	big := strings.Repeat("x", mcp.MaxResponseBytes/2)
	page := mcp.BuildKeysetPage([]string{big, big, big}, []string{"c1", "c2", "c3"}, false)
	assert.True(t, page.Truncated)
	require.Len(t, page.Items, 1)

	after, _, err := mcp.ResolveKeyset(mcp.PageInput{Cursor: page.NextCursor})
	require.NoError(t, err)
	assert.Equal(t, "c1", after)
}

func TestResolveKeyset_RejectsOtherCursors(t *testing.T) {
	offsetCursor := mcp.BuildPage(mcp.Window{Limit: 1}, []int{1, 2}).NextCursor
	for _, cursor := range []string{"!!", "bm9wZQ", offsetCursor} {
		_, _, err := mcp.ResolveKeyset(mcp.PageInput{Cursor: cursor})
		requireToolError(t, err, mcp.CodeInvalidArgument)
	}
}
