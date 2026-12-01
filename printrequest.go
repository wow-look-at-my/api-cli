// --print-request: a request prints itself, and nothing travels.

package main

import (
	"fmt"
	"io"
)

// printRequestMode makes a request print itself in place of the send.
var printRequestMode bool

// printedExitCode marks a run that --print-request stopped.
const printedExitCode = -1

// requestPrinted is the callFailure that stops a run after its request printed.
func requestPrinted() *callFailure {
	return &callFailure{code: printedExitCode, quiet: true, printed: true}
}

// printRequest writes the rendered request to stdout as an HTTP message: the
// request line, the headers, then the body. The carrier goes to errOut, so
// stdout holds the request alone.
func printRequest(p *preparedRequest, carrier string, errOut io.Writer) {
	fmt.Fprintf(execStdout, "%s %s\n", p.Method, p.URL)
	for _, h := range p.Headers {
		fmt.Fprintf(execStdout, "%s: %s\n", h.Name, h.Value)
	}
	if p.Body != "" {
		fmt.Fprintf(execStdout, "\n%s\n", p.Body)
	}
	fmt.Fprintf(errOut, "not sent (--print-request): %s carries this request\n", carrier)
}

// carrierName names what performs a request: a transport, or the built-in client.
func carrierName(t *Transport) string {
	if t == nil {
		return "the built-in client"
	}
	return fmt.Sprintf("transport %q", t.Name)
}
