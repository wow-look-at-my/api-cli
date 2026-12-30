// procs.go holds shortCallProcs.

package main

import "strings"

// shortCallProcs is the thread budget of a call that mostly waits on a program or a server.
const shortCallProcs = 2

// procsFor picks the GOMAXPROCS value for a command line. Zero keeps the current value.
// env is the GOMAXPROCS variable, and the user's choice there wins.
// A server that answers many callers at once keeps every CPU.
func procsFor(argv []string, env string, ncpu int) int {
	if env != "" {
		return 0
	}
	// A --client call only relays, and its later flags belong to the server.
	if _, _, client, _ := clientTarget(argv); !client {
		_, mcpTransport, _, _, _ := preparseGlobals(argv)
		if strings.HasPrefix(mcpTransport, "http://") || strings.HasPrefix(mcpTransport, "sse://") {
			return 0
		}
		if preparseServer(argv) != "" {
			return 0
		}
	}
	return min(shortCallProcs, ncpu)
}
