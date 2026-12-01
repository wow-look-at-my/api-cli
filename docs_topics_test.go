package main

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/go-containers/set"
)

func runDocs(t *testing.T, args ...string) (string, error) {
	t.Helper()
	t.Serial()
	var out bytes.Buffer
	prev := execStdout
	execStdout = &out
	t.Cleanup(func() { execStdout = prev })

	cmd := docsCommand()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestDocsCommand_OnePagePerTopic(t *testing.T) {
	topics := docTopics(docPages)
	require.NotEmpty(t, topics)

	for _, topic := range topics {
		t.Run(topic.name, func(t *testing.T) {
			want, err := os.ReadFile("docs/" + topic.name + ".md")
			require.NoError(t, err)

			out, err := runDocs(t, topic.name)
			require.NoError(t, err)
			assert.Equal(t, string(want), out)
			assert.NotEmpty(t, topic.title)
			assert.NotContains(t, topic.title, "#")
		})
	}
}

func TestDocsCommand_Readme(t *testing.T) {
	out, err := runDocs(t, "readme")
	require.NoError(t, err)
	assert.Equal(t, readmeText, out)
}

func TestDocsCommand_UnknownTopicFails(t *testing.T) {
	out, err := runDocs(t, "no-such-page")
	require.Error(t, err)
	assert.Empty(t, out)
}

// A page name is a subcommand, so it must not take the name of another.
func TestDocsCommand_TopicNamesAreUnique(t *testing.T) {
	seen := map[string]int{}
	for _, sub := range docsCommand().Commands() {
		seen[sub.Name()]++
	}
	for name, count := range seen {
		assert.Equal(t, 1, count, "docs subcommand %q is registered more than once", name)
	}
}

// Every docs/NAME.md the README points at must answer to `docs NAME`.
func TestDocsCommand_ReadmeLinksNameTopics(t *testing.T) {
	names := set.New[string]()
	for _, topic := range docTopics(docPages) {
		names.Add(topic.name)
	}
	links := regexp.MustCompile(`\]\(docs/([a-z0-9-]+)\.md\)`).FindAllStringSubmatch(readmeText, -1)
	require.NotEmpty(t, links)
	for _, link := range links {
		assert.True(t, names.Contains(link[1]), "README links docs/%s.md, which `docs %s` does not print", link[1], link[1])
	}
}
