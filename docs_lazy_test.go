package main

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/go-containers/set"
)

// docsNames lists the subcommands of docs on the root that argv gets.
func docsNames(t *testing.T, argv ...string) set.Set[string] {
	t.Helper()
	t.Serial() // newRoot publishes the transport registry and the download settings.
	names := set.New[string]()
	docs, _, err := newRoot(nil, argv...).Find([]string{"docs"})
	require.NoError(t, err)
	require.Equal(t, "docs", docs.Name(), "docs must be registered for every command line")
	for _, sub := range docs.Commands() {
		names.Add(sub.Name())
	}
	return names
}

func TestNewRoot_PagesLoadOnlyForDocs(t *testing.T) {
	page := docTopics(docPages)[0].name
	assert.False(t, docsNames(t).Contains(page))
	assert.False(t, docsNames(t, "users", "get").Contains(page))
	for _, argv := range [][]string{{"docs"}, {"help", "docs"}, {"__complete", "docs", ""}, {"--config", "x", "docs", page}} {
		assert.True(t, docsNames(t, argv...).Contains(page), "%v", argv)
	}
}

func TestRun_DocsPages(t *testing.T) {
	t.Serial()
	page, err := os.ReadFile("docs/requests.md")
	require.NoError(t, err)
	chdir(t, t.TempDir())
	prev := execStdout
	t.Cleanup(func() { execStdout = prev })

	want := map[string]string{
		"":         readmeDoc(),
		"requests": string(page),
		"readme":   readmeText,
		"schema":   schemaDoc,
		"example":  exampleDoc,
	}
	for name, body := range want {
		argv := []string{"docs"}
		if name != "" {
			argv = append(argv, name)
		}
		var out bytes.Buffer
		execStdout = &out
		assert.Equal(t, 0, run(argv, io.Discard), "%v", argv)
		assert.Equal(t, body, out.String(), "%v", argv)
	}
}
