package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRedactToken(t *testing.T) {
	require.Equal(t, "fatal: *** bad", Redact("fatal: test-token-123 bad", "test-token-123"))
}

func TestSummarize(t *testing.T) {
	done, failed := Summarize([]CheckRun{
		{Name: "lint", Status: "completed", Conclusion: "success"},
		{Name: "docs", Status: "completed", Conclusion: "skipped"},
		{Name: "unit", Status: "completed", Conclusion: "failure"},
		{Name: "e2e", Status: "in_progress"},
	})
	require.False(t, done)
	require.Equal(t, []string{"gh:unit"}, failed)
	done, failed = Summarize(nil)
	require.True(t, done)
	require.Empty(t, failed)
}

func compareServer(t *testing.T, total int, gotPaths *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*gotPaths = append(*gotPaths, r.URL.RequestURI())
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		var files []CompareFile
		for i := (page - 1) * per; i < page*per && i < total; i++ {
			files = append(files, CompareFile{Filename: fmt.Sprintf("f%d.go", i), Status: "modified", Additions: 1, Deletions: 2, Patch: "@@"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCompareFollowsPagination(t *testing.T) {
	var paths []string
	srv := compareServer(t, 120, &paths)
	res, err := GitHub{Base: srv.URL, Tokens: StaticToken("t")}.Compare(context.Background(), "o/r", "main", "abc")
	require.NoError(t, err)
	require.Len(t, res.Files, 120)
	require.False(t, res.Truncated)
	require.Equal(t, "f119.go", res.Files[119].Filename)
	require.Len(t, paths, 3)
	require.Contains(t, paths[0], "/repos/o/r/compare/main...abc?")
}

func TestCompareTruncatesAtGitHubCap(t *testing.T) {
	var paths []string
	srv := compareServer(t, 1000, &paths)
	res, err := GitHub{Base: srv.URL, Tokens: StaticToken("t")}.Compare(context.Background(), "o/r", "main", "abc")
	require.NoError(t, err)
	require.Len(t, res.Files, compareFilesCap)
	require.True(t, res.Truncated)
}
