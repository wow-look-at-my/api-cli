package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTempConfig(t *testing.T, config string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "api.xml")
	require.NoError(t, os.WriteFile(path, []byte(config), 0o600))
	return path
}

// useTempCache points the response cache at a temp dir and hands back a clock
// the test can move.
func useTempCache(t *testing.T) (string, *time.Time) {
	t.Helper()
	t.Serial()
	dir := t.TempDir()
	now := time.Now()
	prevDir, prevNow, prevNoCache := responseCacheDir, cacheNow, noCacheMode
	responseCacheDir = func() (string, error) { return dir, nil }
	cacheNow = func() time.Time { return now }
	t.Cleanup(func() { responseCacheDir, cacheNow, noCacheMode = prevDir, prevNow, prevNoCache })
	return dir, &now
}

// versionServer answers with the number of the call, so a stored body is
// distinguishable from a fresh one.
func versionServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"call": n, "token": r.Header.Get("Authorization")})
	}))
	t.Cleanup(srv.Close)
	swapHTTPClient(t, srv)
	return srv
}

func cachedConfig(url string) string {
	return `<config name="t">
		<command name="call"><run><request cache="5m">
			<url>` + url + `/updates</url>
			<header name="Authorization"><value name="env.CACHE_TEST_TOKEN"/></header>
			<response jq=".call"/>
		</request></run></command>
		<command name="token"><run><request cache="5m">
			<url>` + url + `/updates</url>
			<header name="Authorization"><value name="env.CACHE_TEST_TOKEN"/></header>
			<response jq=".token"/>
		</request></run></command>
		<command name="fresh"><run><request>
			<url>` + url + `/updates</url>
			<response jq=".call"/>
		</request></run></command>
	</config>`
}

func TestCache_SecondRunSendsNothing(t *testing.T) {
	var hits atomic.Int32
	srv := versionServer(t, &hits)
	dir, _ := useTempCache(t)
	t.Setenv("CACHE_TEST_TOKEN", "one")
	config := cachedConfig(srv.URL)

	code, out, errOut := runConfig(t, config, "call")
	require.Equal(t, 0, code, errOut)
	assert.Equal(t, "1", out)

	code, out, _ = runConfig(t, config, "call")
	assert.Equal(t, 0, code)
	assert.Equal(t, "1", out)
	assert.EqualValues(t, 1, hits.Load())

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	info, err := entries[0].Info()
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestCache_TwoCommandsShapeOneStoredBody(t *testing.T) {
	var hits atomic.Int32
	srv := versionServer(t, &hits)
	useTempCache(t)
	t.Setenv("CACHE_TEST_TOKEN", "one")
	config := cachedConfig(srv.URL)

	_, out, _ := runConfig(t, config, "call")
	assert.Equal(t, "1", out)
	_, out, _ = runConfig(t, config, "token")
	assert.Equal(t, `"one"`, out)
	assert.EqualValues(t, 1, hits.Load())
}

func TestCache_ADifferentCredentialSendsAgain(t *testing.T) {
	var hits atomic.Int32
	srv := versionServer(t, &hits)
	useTempCache(t)
	config := cachedConfig(srv.URL)

	t.Setenv("CACHE_TEST_TOKEN", "one")
	_, out, _ := runConfig(t, config, "token")
	assert.Equal(t, `"one"`, out)

	t.Setenv("CACHE_TEST_TOKEN", "two")
	_, out, _ = runConfig(t, config, "token")
	assert.Equal(t, `"two"`, out)
	assert.EqualValues(t, 2, hits.Load())
}

func TestCache_AnExpiredBodyIsSentAgainAndRemoved(t *testing.T) {
	var hits atomic.Int32
	srv := versionServer(t, &hits)
	dir, now := useTempCache(t)
	t.Setenv("CACHE_TEST_TOKEN", "one")
	config := cachedConfig(srv.URL)

	_, out, _ := runConfig(t, config, "call")
	assert.Equal(t, "1", out)

	*now = now.Add(6 * time.Minute)
	_, out, _ = runConfig(t, config, "call")
	assert.Equal(t, "2", out)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestCache_NoCacheSendsAndStoresTheFreshBody(t *testing.T) {
	var hits atomic.Int32
	srv := versionServer(t, &hits)
	useTempCache(t)
	t.Setenv("CACHE_TEST_TOKEN", "one")
	config := cachedConfig(srv.URL)

	_, out, _ := runConfig(t, config, "call")
	assert.Equal(t, "1", out)
	_, out, _ = runConfig(t, config, "--no-cache", "call")
	assert.Equal(t, "2", out)
	_, out, _ = runConfig(t, config, "call")
	assert.Equal(t, "2", out)
	assert.EqualValues(t, 2, hits.Load())
}

func TestCache_ARequestWithoutCacheAlwaysSends(t *testing.T) {
	var hits atomic.Int32
	srv := versionServer(t, &hits)
	dir, _ := useTempCache(t)
	config := cachedConfig(srv.URL)

	_, out, _ := runConfig(t, config, "fresh")
	assert.Equal(t, "1", out)
	_, out, _ = runConfig(t, config, "fresh")
	assert.Equal(t, "2", out)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestCache_AFailedRequestStoresNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	swapHTTPClient(t, srv)
	dir, _ := useTempCache(t)

	code, _, errOut := runConfig(t, cachedConfig(srv.URL), "call")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "HTTP 502")

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestCache_LoadRejectsWhatItCannotHonour(t *testing.T) {
	tests := []struct {
		name  string
		attrs string
		extra string
		want  string
	}{
		{name: "not a duration", attrs: `cache="soon"`, want: "want a duration"},
		{name: "zero", attrs: `cache="0"`, want: "must be greater than zero"},
		{name: "with allow-status", attrs: `cache="5m" allow-status="404"`, want: "remove one of them"},
		{name: "under a stream", attrs: `cache="5m"`, extra: `<stream mode="lines"/>`, want: "remove cache= from this request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := `<config name="t"><command name="a"><run><request ` + tt.attrs + `><url>http://x/</url></request></run>` + tt.extra + `</command></config>`
			_, err := Load(writeTempConfig(t, config))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}
