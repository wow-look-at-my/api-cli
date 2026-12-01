package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cursorServer serves pages. Each page names the cursor of the next, and the
// last names none.
func cursorServer(t *testing.T, cursors *[]string) *httptest.Server {
	t.Helper()
	pages := map[string]string{
		"":   `{"items":[1,2],"next_cursor":"b"}`,
		"b":  `{"items":[3,4],"next_cursor":"c"}`,
		"c":  `{"items":[5]}`,
		"p0": `{"items":["a"],"more":true}`,
		"p1": `{"items":["b"],"more":false}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("cursor")
		if page := r.URL.Query().Get("page"); page != "" {
			key = "p" + page
		}
		*cursors = append(*cursors, key)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(pages[key]))
	}))
	t.Cleanup(srv.Close)
	swapHTTPClient(t, srv)
	return srv
}

func pagedConfig(url, stepAttrs string) string {
	return `<config name="t"><command name="all">
		<steps><step name="pages" ` + stepAttrs + `>
			<run><request>
				<url>` + url + `/issues</url>
				<query><if test="prev.next_cursor"><param name="cursor"><value name="prev.next_cursor"/></param></if></query>
			</request></run>
		</step></steps>
		<run>echo <value expr="{{ toJson (collect &quot;items&quot; .result.pages) }}"/></run>
	</command></config>`
}

// numberedConfig pages by number, and writes while= in its element form.
func numberedConfig(url string) string {
	step := `<step name="pages"><while>{{ .more }}</while><run><request><url>` + url + `/events?page=<value name="page"/></url></request></run></step>`
	return `<config name="t"><command name="all"><steps>` + step + `</steps>` +
		`<run>echo <value expr="{{ toJson (collect &quot;items&quot; .result.pages) }}"/></run></command></config>`
}

func TestPages_FollowsTheCursorToTheLastPage(t *testing.T) {
	var cursors []string
	srv := cursorServer(t, &cursors)

	code, out, errOut := runConfig(t, pagedConfig(srv.URL, `while="{{ .next_cursor }}"`), "--quiet", "all")

	require.Equal(t, 0, code, errOut)
	assert.Equal(t, "[1,2,3,4,5]\n", out)
	assert.Equal(t, []string{"", "b", "c"}, cursors)
}

func TestPages_ElementFormOfWhile(t *testing.T) {
	var cursors []string
	srv := cursorServer(t, &cursors)
	config := numberedConfig(srv.URL)

	code, out, errOut := runConfig(t, config, "--quiet", "all")

	require.Equal(t, 0, code, errOut)
	assert.Equal(t, "[\"a\",\"b\"]\n", out)
	assert.Equal(t, []string{"p0", "p1"}, cursors)
}

func TestPages_FailsWhenPagesAreLeftAtTheLimit(t *testing.T) {
	var cursors []string
	srv := cursorServer(t, &cursors)

	code, out, errOut := runConfig(t, pagedConfig(srv.URL, `while="{{ .next_cursor }}" attempts="2"`), "all")

	assert.Equal(t, 1, code)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "still held after 2 page(s)")
	assert.Len(t, cursors, 2)
}

func TestPages_AFailedPageFailsTheStep(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 2 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, `{"items":[1],"next_cursor":"b"}`)
	}))
	t.Cleanup(srv.Close)
	swapHTTPClient(t, srv)

	code, out, errOut := runConfig(t, pagedConfig(srv.URL, `while="{{ .next_cursor }}"`), "all")

	assert.Equal(t, 1, code)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "HTTP 500")
}

func TestPages_WhileAndUntilAreExclusive(t *testing.T) {
	_, err := Load(writeTempConfig(t, pagedConfig("http://x", `while="{{ .a }}" until="{{ .b }}"`)))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "a step takes one of them")
}

func TestPages_AttemptsAloneStillNeedsAPredicate(t *testing.T) {
	_, err := Load(writeTempConfig(t, pagedConfig("http://x", `attempts="3"`)))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "they need until= or while=")
}
