// version is stamped at build time with -ldflags "-X main.version=...".

package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

// version is stamped at build time with -ldflags "-X main.version=...".
var version string

func main() {
	runtime.GOMAXPROCS(procsFor(os.Args[1:], os.Getenv("GOMAXPROCS"), runtime.GOMAXPROCS(0)))
	os.Exit(run(os.Args[1:], os.Stderr))
}

// run is the process body, split out of main for testability.
func run(argv []string, errOut io.Writer) int {
	// A client loads no config. The server holds the only copy, so both cannot disagree.
	if sock, rest, ok, err := clientTarget(argv); ok {
		if err != nil {
			fmt.Fprintln(errOut, "error:", err)
			return 2
		}
		return runClient(sock, rest, os.Stdin, os.Stdout, os.Stderr, errOut)
	}
	cfgPath, mcpTransport, corsValue, envVars, installMocks := preparseGlobals(argv)
	if serverSock := preparseServer(argv); serverSock != "" {
		if cfgPath == "" {
			fmt.Fprintln(errOut, "error: --server needs --config: the server holds the contract")
			return 2
		}
		if _, err := Load(cfgPath); err != nil {
			fmt.Fprintln(errOut, "error:", err)
			return 2
		}
		return runServer(cfgPath, serverSock, errOut)
	}

	if err := applyEnvVars(envVars); err != nil {
		fmt.Fprintln(errOut, "error:", err)
		return 2
	}
	if cfgPath == "" {
		if _, err := os.Stat("api.xml"); err == nil {
			cfgPath = "api.xml"
		}
	}

	var cfg *Config
	if cfgPath != "" {
		loaded, err := Load(cfgPath)
		if err != nil {
			fmt.Fprintln(errOut, "error:", err)
			return 2
		}
		cfg = loaded
	}

	// No config and user invoked a real subcommand — they need a config.
	if cfg == nil && ((!isHelpInvocation(argv) && !isDocsInvocation(argv) && !isVersionInvocation(argv)) || mcpTransport != "" || installMocks != "") {
		fmt.Fprintln(errOut, "error: no config found; pass --config <path> or place api.xml in the current directory")
		return 2
	}

	if installMocks != "" {
		if err := installMockWrappers(cfg, cfgPath, installMocks, execStdout); err != nil {
			fmt.Fprintln(errOut, "error:", err)
			return 2
		}
		return 0
	}

	if mcpTransport != "" {
		corsLevel, err := parseCorsLevel(corsValue)
		if err != nil {
			fmt.Fprintln(errOut, "error:", err)
			return 2
		}
		return runMCP(mcpTransport, cfg, corsLevel)
	}

	root := newRoot(cfg, argv...)
	root.SetArgs(argv)
	if err := root.Execute(); err != nil {
		return 1
	}
	if exitCode == printedExitCode {
		return 0
	}
	return exitCode
}

// newRoot builds the root cobra.Command. When cfg is nil, the root has no
// subcommands. It exists solely so `--help` and bare invocation can print
// cobra's usage screen with the --config flag visible.
//
// argv is the command line the root is for. The docs pages load only when it names docs.
func newRoot(cfg *Config, argv ...string) *cobra.Command {
	name := "api-cli"
	short := "Declarative CLI. Provide a config via --config <path> or ./api.xml."
	if cfg != nil {
		name = cfg.Name
		if cfg.Description != "" {
			short = cfg.Description
		}
	}

	// Installed here rather than at load time so every path that turns a config into runnable commands publishes the registry.
	installTransports(cfg)
	installConfigDir(cfg)
	installDownloads(cfg)

	root := &cobra.Command{
		Use:          name,
		Short:        short,
		Version:      buildVersion(),
		SilenceUsage: true,
	}
	// Declared so --help lists them.
	root.PersistentFlags().String("config", "", "Path to config file: XML (default: ./api.xml).")
	root.PersistentFlags().String("mcp", "", `Run as MCP server. Value: "stdio", "http://<addr>", or "sse://<addr>".`)
	root.PersistentFlags().String("cors", "strict", "CORS policy for MCP HTTP/SSE: disabled|permissive|strict|enabled.")
	root.PersistentFlags().String("server", "", "Serve --config on this unix socket for --client callers, then exit when stopped.")
	root.PersistentFlags().String("client", "", "As the first flag: run the rest of the command line on the --server at this unix socket. Needs no config.")
	root.PersistentFlags().String("install-mocks", "", "Write one wrapper script per <mock> leaf into this directory, then exit.")
	root.PersistentFlags().StringArray("var", nil, "Set an environment variable (KEY=VALUE). Repeatable.")
	root.PersistentFlags().BoolP("quiet", "q", false, "Suppress execution count on stderr.")
	root.PersistentFlags().BoolP("yes", "y", false, "Skip confirmation prompts.")
	root.PersistentFlags().Bool("verbose", false, "Show commands being executed, exit codes, and condition results on stderr.")
	root.PersistentFlags().Bool("debug", false, "Show full execution details on stderr (implies --verbose).")
	root.PersistentFlags().Bool("print-request", false, "Print the first request the run reaches (method, URL, headers, body) and send nothing.")
	root.PersistentFlags().Bool("no-cache", false, "Send every request, and skip the body a <request cache=> stored. The fresh body is stored.")
	root.PersistentFlags().Bool("no-format", false, "Disable output formatting (synonym for --format=raw).")
	root.PersistentFlags().String("format", "auto", "Output formatting mode: raw|auto|always.")
	root.PersistentFlags().String("view", "", "Select a named view from the active format (overrides selectors).")
	root.PersistentFlags().String("as", "", "Force a <fields> representation: table|list|lines|raw|json|markdown|csv|timeline (default: auto).")
	root.PersistentFlags().String("watch", "", "Re-run the command on an interval and repaint in place: a duration (2s) or seconds (2). Overrides the config's watch=; \"off\" runs once.")
	root.PersistentFlags().Int("concurrency", defaultConcurrency, "Parallel downloads for <download> hand-offs.")
	root.PersistentFlags().String("download-dir", ".", "Base directory for <download> destinations.")
	root.PersistentFlags().Bool("no-tui", false, "Disable the download TUI; report progress as plain lines.")

	if cfg != nil {
		for _, c := range cfg.Commands {
			root.AddCommand(buildCommand(c, cfg.Vars, cfg.Preconditions, cfg.Command, cfg.Request, cfg.Cwd, cfg.Stdin, "", "", nil, cfg.Formats))
		}
		root.AddCommand(tuiCommand(cfg))
		installSuggestCompletion(root, cfg)
	} else {
		// Cobra's default help template only renders the flags/usage block for
		// Runnable commands (or commands with subcommands).
		root.RunE = func(c *cobra.Command, args []string) error {
			return c.Help()
		}
	}
	if isDocsInvocation(argv) {
		root.AddCommand(docsCommand())
	} else {
		root.AddCommand(docsRoot())
	}
	return root
}

// isVersionInvocation reports whether argv asks for the version.
func isVersionInvocation(argv []string) bool {
	for _, a := range argv {
		if a == "--version" {
			return true
		}
	}
	return false
}

// buildVersion reports the version stamped into the binary. A `go build` of a
// working tree stamps nothing, so a development build says so rather than
// claiming a release number.
func buildVersion() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	return info.Main.Version
}

// isHelpInvocation reports whether argv is a plain help request: no args at
// all, or any form of the help flag/subcommand.
func isHelpInvocation(argv []string) bool {
	if len(argv) == 0 {
		return true
	}
	for _, a := range argv {
		if a == "--help" || a == "-h" || a == "help" {
			return true
		}
	}
	return false
}

func preparseGlobalFlags(argv []string) (configPath, mcpTransport, corsValue string, envVars []string) {
	configPath, mcpTransport, corsValue, envVars, _ = preparseGlobals(argv)
	return
}

// preparseGlobals is the whole pre-parse. preparseGlobalFlags is the narrower
// view of it, for the callers that never install anything.
func preparseGlobals(argv []string) (configPath, mcpTransport, corsValue string, envVars []string, installMocks string) {
	pre := &cobra.Command{SilenceErrors: true, SilenceUsage: true}
	pre.SetOut(io.Discard)
	pre.SetErr(io.Discard)
	pre.FParseErrWhitelist.UnknownFlags = true

	pre.Flags().String("config", "", "")
	pre.Flags().String("mcp", "", "")
	pre.Flags().String("cors", "strict", "")
	pre.Flags().StringArray("var", nil, "")
	pre.Flags().String("install-mocks", "", "")

	_ = pre.ParseFlags(argv)
	configPath, _ = pre.Flags().GetString("config")
	mcpTransport, _ = pre.Flags().GetString("mcp")
	corsValue, _ = pre.Flags().GetString("cors")
	envVars, _ = pre.Flags().GetStringArray("var")
	installMocks, _ = pre.Flags().GetString("install-mocks")
	return
}

// preparseServer reports the socket of --server, or "".
func preparseServer(argv []string) string {
	pre := &cobra.Command{SilenceErrors: true, SilenceUsage: true}
	pre.SetOut(io.Discard)
	pre.SetErr(io.Discard)
	pre.FParseErrWhitelist.UnknownFlags = true
	pre.Flags().String("server", "", "")
	_ = pre.ParseFlags(argv)
	sock, _ := pre.Flags().GetString("server")
	return sock
}

// applyEnvVars parses KEY=VALUE pairs and sets them as process environment
// variables so they're visible via {{.env.KEY}} in templates.
func applyEnvVars(vars []string) error {
	for _, v := range vars {
		i := strings.IndexByte(v, '=')
		if i <= 0 {
			return fmt.Errorf("--var %q: expected KEY=VALUE", v)
		}
		if err := os.Setenv(v[:i], v[i+1:]); err != nil {
			return fmt.Errorf("--var %q: %w", v, err)
		}
	}
	return nil
}
