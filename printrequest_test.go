package main

import _ "embed"

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runConfig writes a config to a temp dir and runs the binary's own entry
// point against it. The exit code is the one a shell sees.
func runConfig(t *testing.T, config string, argv ...string) (int, string, string) {
	t.Helper()
	t.Serial()
	path := filepath.Join(t.TempDir(), "api.xml")
	require.NoError(t, os.WriteFile(path, []byte(config), 0o600))

	var out, errBuf bytes.Buffer
	prevOut, prevErr, prevCode, prevPrint := execStdout, execStderr, exitCode, printRequestMode
	execStdout, execStderr, exitCode = &out, &errBuf, 0
	prevTransports, prevDefault := transports, defaultTransport
	t.Cleanup(func() {
		execStdout, execStderr, exitCode, printRequestMode = prevOut, prevErr, prevCode, prevPrint
		transports, defaultTransport = prevTransports, prevDefault
	})

	code := run(append([]string{"--config", path}, argv...), &errBuf)
	return code, out.String(), errBuf.String()
}

func countingServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":7}`))
	}))
	t.Cleanup(srv.Close)
	swapHTTPClient(t, srv)
	return srv
}

func TestPrintRequest_ShowsTheRequestAndSendsNothing(t *testing.T) {
	var hits atomic.Int32
	srv := countingServer(t, &hits)
	config := `<config name="t"><command name="send"><arg name="id"/>
		<run><request method="POST">
			<url>` + srv.URL + `/things/<value name="arg.id"/></url>
			<query><param name="page">2</param></query>
			<header name="Accept">application/json</header>
			<body>{"name":"x"}</body>
			<response jq=".id"/>
		</request></run>
	</command></config>`

	code, out, errOut := runConfig(t, config, "--print-request", "send", "42")

	assert.Equal(t, 0, code)
	assert.Equal(t, "POST "+srv.URL+"/things/42?page=2\nAccept: application/json\n\n{\"name\":\"x\"}\n", out)
	assert.Contains(t, errOut, "not sent (--print-request): the built-in client carries this request")
	assert.NotContains(t, errOut, "error:")
	assert.Zero(t, hits.Load())
}

func TestPrintRequest_StopsAtTheFirstStep(t *testing.T) {
	var hits atomic.Int32
	srv := countingServer(t, &hits)
	config := `<config name="t"><command name="chain">
		<steps><step name="first" retries="2">
			<run><request><url>` + srv.URL + `/first</url></request></run>
		</step></steps>
		<run><request><url>` + srv.URL + `/second/<value name="result.first.id"/></url></request></run>
	</command></config>`

	code, out, errOut := runConfig(t, config, "--print-request", "chain")

	assert.Equal(t, 0, code)
	assert.Equal(t, "GET "+srv.URL+"/first\n", out)
	assert.NotContains(t, errOut, "retry")
	assert.Zero(t, hits.Load())
}

func TestPrintRequest_OverWithSkipPrintsOneElement(t *testing.T) {
	var hits atomic.Int32
	srv := countingServer(t, &hits)
	config := `<config name="t"><command name="fan"><arg name="ids" variadic="true"/>
		<steps><step name="each" over="arg.ids" on-error="skip">
			<run><request><url>` + srv.URL + `/item/<value name="item"/></url></request></run>
		</step></steps>
		<run>true</run>
	</command></config>`

	code, out, _ := runConfig(t, config, "--print-request", "fan", "a", "b")

	assert.Equal(t, 0, code)
	assert.Equal(t, "GET "+srv.URL+"/item/a\n", out)
	assert.Zero(t, hits.Load())
}

func TestPrintRequest_NamesTheTransport(t *testing.T) {
	config := testPrintRequest_NamesTheTransportXml

	code, out, errOut := runConfig(t, config, "--print-request", "get")

	assert.Equal(t, 0, code)
	assert.Equal(t, "GET http://internal.example/x\n", out)
	assert.Contains(t, errOut, `transport "corp" carries this request`)
}

func TestPrintRequest_IsRefusedFromAClient(t *testing.T) {
	assert.True(t, serverOnlyFlags.Contains("print-request"))
}

func TestJQRuntimeErrorNamesTheProgram(t *testing.T) {
	_, err := runJQ("map(.n / 2)", []any{map[string]any{"n": "a"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot divide")
	assert.Contains(t, err.Error(), `in the program "map(.n / 2)"`)
}

//go:embed testdata/test-print-request-names-the-transport.xml
var testPrintRequest_NamesTheTransportXml string
