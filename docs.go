// readmeDoc is the README followed by every page under docs/.

package main

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	spec "github.com/wow-look-at-my/api-cli-spec"
)

//go:embed README.md
var readmeText string

//go:embed docs/*.md
var docPages embed.FS

// readmeDoc is the README followed by every page under docs/.
var readmeDoc = sync.OnceValue(func() string { return joinDocs(readmeText, docPages) })

func joinDocs(readme string, pages fs.FS) string {
	names, err := fs.Glob(pages, "docs/*.md")
	if err != nil {
		panic(err)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(readme)
	for _, name := range names {
		body, err := fs.ReadFile(pages, name)
		if err != nil {
			panic(err)
		}
		b.WriteString("\n")
		b.Write(body)
	}
	return b.String()
}

// docTopic is one page under docs/. Its name is the file name without the extension.
type docTopic struct {
	name, title, body string
}

// docTopics lists the pages under docs/ in name order. A title is the first heading of its page.
func docTopics(pages fs.FS) []docTopic {
	names, err := fs.Glob(pages, "docs/*.md")
	if err != nil {
		panic(err)
	}
	sort.Strings(names)
	var out []docTopic
	for _, name := range names {
		body, err := fs.ReadFile(pages, name)
		if err != nil {
			panic(err)
		}
		heading, _, _ := strings.Cut(string(body), "\n")
		out = append(out, docTopic{
			name:  strings.TrimSuffix(path.Base(name), ".md"),
			title: strings.TrimSpace(strings.TrimLeft(heading, "#")),
			body:  string(body),
		})
	}
	return out
}

func pageCommand(name, title, body string) *cobra.Command {
	return &cobra.Command{
		Use:          name,
		Short:        title,
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprint(execStdout, body)
			return nil
		},
	}
}

// The grammar comes from the specification module.
var schemaDoc = spec.Schema

//go:embed api.example.xml
var exampleDoc string

// docsCommand is `docs` with one subcommand per page.
func docsCommand() *cobra.Command {
	cmd := docsRoot()
	for _, page := range docTopics(docPages) {
		cmd.AddCommand(pageCommand(page.name, page.title, page.body))
	}
	return cmd
}

// docsRoot is `docs` without the pages under docs/, and it reads none of them.
func docsRoot() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "docs",
		Short:        "Print embedded documentation",
		Long:         "Print the embedded documentation: every page at once, or the one page a subcommand names.",
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprint(execStdout, readmeDoc())
			return nil
		},
	}

	cmd.AddCommand(pageCommand("readme", "The overview (README.md)", readmeText))

	cmd.AddCommand(&cobra.Command{
		Use:          "schema",
		Short:        "Print the XSD schema for config files",
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprint(execStdout, schemaDoc)
			return nil
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:          "example",
		Short:        "Print the example config (api.example.xml)",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprint(execStdout, exampleDoc)
			return nil
		},
	})

	return cmd
}

func isDocsInvocation(argv []string) bool {
	for _, a := range argv {
		if a == "docs" {
			return true
		}
	}
	return false
}
