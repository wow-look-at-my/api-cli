// httpClient performs request-form leaves.

package main

import (
	"encoding/json"
	"fmt"
	"github.com/wow-look-at-my/api-cli/fields"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/itchyny/gojq"
)

// httpClient performs request-form leaves. A package var so tests can point it at an httptest.Server.
var httpClient = &http.Client{Timeout: 60 * time.Second}

// preparedRequest is a request with every template rendered — what goes on
// the wire.
type preparedRequest struct {
	Method  string
	URL     string // includes the query string
	Body    string
	Headers []renderedHeader
	// AllowStatus holds the error statuses this request treats as an answer.
	AllowStatus []int
}

// allows reports whether status is a single the request asked to keep.
func (p *preparedRequest) allows(status int) bool {
	for _, s := range p.AllowStatus {
		if s == status {
			return true
		}
	}
	return false
}

type renderedHeader struct{ Name, Value string }

// doHTTPStream performs a prepared request with the built-in client and returns
// the response body as a stream rather than as a captured string. The caller
// closes it.
//
// This is the <stream> source. The body is what the chunker cuts, so reading it
// whole earliest would defeat the feature on the a single input it exists for.
// The status check is the a single doHTTP makes, and it happens before the
// earliest byte is handed over. An error status fails the run instead of
// streaming an error page as though it were the source.
func doHTTPStream(p *preparedRequest, errOut io.Writer) (io.ReadCloser, int) {
	var body io.Reader
	if p.Body != "" {
		body = strings.NewReader(p.Body)
	}
	httpReq, err := http.NewRequestWithContext(runCtx, p.Method, p.URL, body)
	if err != nil {
		fmt.Fprintln(errOut, "error: build request:", err)
		return nil, 1
	}
	for _, h := range p.Headers {
		httpReq.Header.Set(h.Name, h.Value)
	}

	logVerbose("stream: request: %s %s", p.Method, p.URL)
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		fmt.Fprintln(errOut, "error: request failed:", err)
		return nil, 1
	}

	if resp.StatusCode >= 400 && !p.allows(resp.StatusCode) {
		defer resp.Body.Close()
		fmt.Fprintf(errOut, "error: HTTP %d %s\n", resp.StatusCode, strings.TrimSpace(resp.Status))
		return nil, 1
	}
	logVerbose("stream: request: status %d, streaming the body", resp.StatusCode)
	return resp.Body, 0
}

// The request travels over the built-in net/http client, or over the
// <transport> program the config selects for it (see transport.go).
func runRequest(req *Request, data map[string]any, errOut io.Writer) (runBody, int) {
	out, fail := performRequest(req, data, errOut)
	if fail != nil {
		fail.report(errOut, "")
		return runBody{}, fail.code
	}
	return out, 0
}

// callFailure is a call that produced no answer.
type callFailure struct {
	code   int
	msg    string
	detail string
	// quiet marks a command's own non-zero exit.
	quiet bool
	// printed marks a request that --print-request showed and did not send.
	printed bool
}

func (f *callFailure) Error() string { return f.msg }

// report writes the failure as an error line. A non-empty where names the step
// and element it belongs to.
func (f *callFailure) report(w io.Writer, where string) {
	if f.printed {
		return
	}
	if where != "" {
		fmt.Fprintf(w, "error: %s: %s\n", where, f.msg)
	} else {
		fmt.Fprintln(w, "error:", f.msg)
	}
	if f.detail != "" {
		fmt.Fprintln(w, f.detail)
	}
}

func failed(format string, args ...any) *callFailure {
	return &callFailure{code: 1, msg: fmt.Sprintf(format, args...)}
}

// performRequest is runRequest without the report. Only a transport program's
// own stderr reaches errOut here.
func performRequest(req *Request, data map[string]any, errOut io.Writer) (runBody, *callFailure) {
	prepared, err := prepareRequest(req, data)
	if err != nil {
		return runBody{}, failed("%v", err)
	}

	transport, err := resolveTransport(req)
	if err != nil {
		return runBody{}, failed("%v", err)
	}

	if printRequestMode {
		printRequest(prepared, carrierName(transport), errOut)
		return runBody{}, requestPrinted()
	}

	body := runBody{format: declaredFormat(req.Decode)}
	key, ttl := "", cacheTTL(req)
	if ttl > 0 {
		key = cacheKey(carrierName(transport), prepared)
		if stored, ok := readCache(key); ok && !noCacheMode {
			logVerbose("request: %s %s answered from the cache", prepared.Method, prepared.URL)
			if body.format != "" {
				stored.format = body.format
			}
			return shapeResponse(req, stored, data)
		}
	}
	var fail *callFailure
	if transport != nil {
		// A transport program reports an exit code, and the status it saw is not
		// ours to read. Saying so beats an attribute that quietly does nothing.
		if len(prepared.AllowStatus) > 0 {
			return runBody{}, failed("allow-status needs the built-in client, and transport %q reports an exit code rather than a status. Write transport=%q on this request to opt it out of the default transport, or let the program fail and branch in a <step when=>.",
				transport.Name, builtinTransportName)
		}
		body.text, fail = runViaTransport(transport, prepared, data, errOut)
	} else {
		var raw []byte
		var contentType string
		raw, contentType, fail = doHTTP(prepared)
		body.text = string(raw)
		// A program hands back bytes alone, so only this path has a type to follow.
		if fail == nil && body.format == "" {
			body.format = responseFormat(contentType, body.text)
		}
	}
	if fail != nil {
		return runBody{}, fail
	}
	if key != "" {
		storeResponse(key, body, ttl, errOut)
	}
	return shapeResponse(req, body, data)
}

// shapeResponse applies the request's <response jq=> to a body, fresh or stored.
func shapeResponse(req *Request, body runBody, data map[string]any) (runBody, *callFailure) {
	if req.Response == nil {
		return body, nil
	}
	out, err := applyJQ(req.Response.JQ, body, data)
	if err != nil {
		return runBody{}, failed("%v", err)
	}
	return out, nil
}

// bodyExcerptLen caps how much of an unexpected body an error shows.
const bodyExcerptLen = 200

// bodyExcerpt is the start of a body, quoted onto a single line.
func bodyExcerpt(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > bodyExcerptLen {
		s = strings.ToValidUTF8(s[:bodyExcerptLen], "") + "..."
	}
	return fmt.Sprintf("%q", s)
}

// prepareRequest renders every part of a request against the data context.
func prepareRequest(req *Request, data map[string]any) (*preparedRequest, error) {
	method, err := renderString(req.Method, data)
	if err != nil {
		return nil, fmt.Errorf("render method: %w", err)
	}
	p := &preparedRequest{Method: strings.TrimSpace(method), AllowStatus: req.AllowStatus}
	if p.Method == "" {
		p.Method = "GET"
	}

	rawURL, err := renderString(req.URL, data)
	if err != nil {
		return nil, fmt.Errorf("render url: %w", err)
	}
	p.URL = strings.TrimSpace(rawURL)

	qs, err := buildRequestQuery(req, data)
	if err != nil {
		return nil, err
	}
	if qs != "" {
		if strings.Contains(p.URL, "?") {
			p.URL += "&" + qs
		} else {
			p.URL += "?" + qs
		}
	}

	if req.Body != "" {
		if p.Body, err = renderString(req.Body, data); err != nil {
			return nil, fmt.Errorf("render body: %w", err)
		}
	}

	if p.Headers, err = renderHeaders(req.Headers, data); err != nil {
		return nil, err
	}
	return p, nil
}

// doHTTP performs a prepared request with the built-in client and returns the
// response body. A 4xx/5xx status is a failure, like `curl -f`, unless the
// request named that status in allow-status.
func doHTTP(p *preparedRequest) (raw []byte, contentType string, fail *callFailure) {
	var body io.Reader
	if p.Body != "" {
		body = strings.NewReader(p.Body)
	}
	httpReq, err := http.NewRequestWithContext(runCtx, p.Method, p.URL, body)
	if err != nil {
		return nil, "", failed("build request: %v", err)
	}
	for _, h := range p.Headers {
		httpReq.Header.Set(h.Name, h.Value)
	}

	logVerbose("request: %s %s", p.Method, p.URL)
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, "", failed("request failed: %v", err)
	}
	defer resp.Body.Close()

	raw, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", failed("read response: %v", err)
	}
	contentType = resp.Header.Get("Content-Type")
	logVerbose("request: status %d (%d bytes, Content-Type %q)", resp.StatusCode, len(raw), contentType)

	if resp.StatusCode >= 400 {
		if p.allows(resp.StatusCode) {
			logVerbose("request: status %d allowed by allow-status", resp.StatusCode)
			return raw, contentType, nil
		}
		fail := failed("HTTP %d %s", resp.StatusCode, strings.TrimSpace(resp.Status))
		fail.detail = strings.TrimSpace(string(raw))
		return nil, "", fail
	}
	return raw, contentType, nil
}

// buildRequestQuery assembles the URL-encoded query string (no leading "?")
// from the request's `from` map and explicit <param> children. Params whose
// `When` path is falsy are skipped; empty values are dropped.
func buildRequestQuery(req *Request, data map[string]any) (string, error) {
	values := url.Values{}
	if req.QueryFrom != "" {
		m := lookupPath(data, req.QueryFrom)
		if mm, ok := m.(map[string]any); ok {
			keys := sortedKeys(mm)
			for _, k := range keys {
				if err := addQueryValue(values, k, mm[k]); err != nil {
					return "", err
				}
			}
		}
	}
	for _, p := range req.Query {
		if p.When != "" && !templateTruthy(lookupPath(data, p.When)) {
			continue
		}
		name, err := renderString(p.Name, data)
		if err != nil {
			return "", fmt.Errorf("render query name: %w", err)
		}
		val, err := renderString(p.Value, data)
		if err != nil {
			return "", fmt.Errorf("render query %q: %w", name, err)
		}
		if val != "" {
			values.Add(name, val)
		}
	}
	return values.Encode(), nil
}

// renderHeaders renders the declared headers in order, dropping those whose
// `When` path is falsy and those whose name renders empty.
func renderHeaders(headers []Header, data map[string]any) ([]renderedHeader, error) {
	var out []renderedHeader
	for _, h := range headers {
		if h.When != "" && !templateTruthy(lookupPath(data, h.When)) {
			continue
		}
		name, err := renderString(h.Name, data)
		if err != nil {
			return nil, fmt.Errorf("render header name: %w", err)
		}
		val, err := renderString(h.Value, data)
		if err != nil {
			return nil, fmt.Errorf("render header %q: %w", name, err)
		}
		if name == "" {
			continue
		}
		out = append(out, renderedHeader{Name: name, Value: val})
	}
	return out, nil
}

// contextPath matches a bare dotted name — the `var.filter` form of a jq= attribute.
var contextPath = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)*$`)

// jqProgram resolves a <response jq=> attribute to the program this invocation
// runs. The attribute is a template, like <url> and <body>: a single that
// carries a placeholder renders against the leaf context. The program can
// depend on this run's args and flags. A bare dotted name is a context path
// instead, which is how a config keeps its program in a <var>. Anything else
// is the program itself.
func jqProgram(spec string, data map[string]any) (string, error) {
	spec = strings.TrimSpace(spec)
	switch {
	case spec == "":
		return "", nil
	case strings.Contains(spec, "{{"):
		out, err := renderString(spec, data)
		if err != nil {
			return "", fmt.Errorf("render jq %q: %w", spec, err)
		}
		return strings.TrimSpace(out), nil
	case !contextPath.MatchString(spec):
		return spec, nil
	}

	v, ok := fields.Lookup(data, spec)
	if !ok || v == nil {
		return "", fmt.Errorf("response jq=%q resolved to nothing: a bare name is a context path and must name a string (write \". | %s\" to mean the jq builtin)", spec, spec)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("response jq=%q is %s, not a jq program", spec, fields.JSONTypeName(v))
	}
	return strings.TrimSpace(s), nil
}

// applyJQ runs the request's jq program over the decoded body and returns the result(s) as indented JSON. An empty program pretty-prints a JSON body, and passes a body in any other format through as it arrived.
//
// A body in no declared format is read as JSON. One that is not JSON passes through only when no jq= is set. A config that names a program expects data, so an SSO page or a proxy error fails here instead of reaching until= and the templates.
func applyJQ(jqSpec string, body runBody, data map[string]any) (runBody, error) {
	hasProgram := strings.TrimSpace(jqSpec) != ""
	input, isJSON, err := jqInput(body, hasProgram)
	if err != nil {
		return runBody{}, err
	}
	if !isJSON && !hasProgram {
		return body, nil
	}

	program, err := jqProgram(jqSpec, data)
	if err != nil {
		return runBody{}, err
	}
	out, err := runJQ(program, input)
	if err != nil {
		return runBody{}, err
	}
	return runBody{text: out}, nil
}

// jqInput decodes a body into the plain JSON types gojq reads. isJSON reports
// that the body itself was JSON, which is what an empty program pretty-prints.
func jqInput(body runBody, hasProgram bool) (input any, isJSON bool, err error) {
	raw := []byte(body.text)
	switch body.format {
	case "":
		if err := json.Unmarshal(raw, &input); err != nil {
			if hasProgram {
				return nil, false, fmt.Errorf("response is not JSON, and jq= reads data. Name the format with decode= on the <run>; the body starts with %s", bodyExcerpt(raw))
			}
			return nil, false, nil
		}
		return input, true, nil
	case "json":
		isJSON = strings.TrimSpace(body.text) != ""
	}
	if !isJSON && !hasProgram {
		return nil, false, nil
	}
	decoded, err := body.decode()
	if err != nil {
		return nil, false, err
	}
	// gojq takes the types encoding/json produces, and a decoder's int64 is not among them.
	plain, err := json.Marshal(decoded)
	if err != nil {
		return nil, false, fmt.Errorf("the decoded body does not convert to JSON: %w", err)
	}
	if err := json.Unmarshal(plain, &input); err != nil {
		return nil, false, err
	}
	return input, isJSON, nil
}

// runJQ runs a jq program over input and prints what it produces. An empty
// program prints the input.
func runJQ(program string, input any) (string, error) {
	if program == "" {
		return marshalJSON(input)
	}

	query, err := gojq.Parse(program)
	if err != nil {
		return "", fmt.Errorf("parse jq %q: %w", program, err)
	}
	code, err := gojq.Compile(query)
	if err != nil {
		return "", fmt.Errorf("compile jq: %w", err)
	}

	var results []any
	iter := code.Run(input)
	for {
		v, ok := iter.Next()
		if !ok {
			break
		}
		if e, ok := v.(error); ok {
			if _, halt := e.(*gojq.HaltError); halt {
				break
			}
			return "", fmt.Errorf("jq: %w, in the program %s", e, bodyExcerpt([]byte(program)))
		}
		results = append(results, v)
	}

	switch len(results) {
	case 0:
		return "", nil
	case 1:
		return marshalJSON(results[0])
	default:
		parts := make([]string, len(results))
		for i, r := range results {
			s, err := marshalJSON(r)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return strings.Join(parts, "\n"), nil
	}
}

// marshalJSON and sortedKeys live in the fields package, which needs them for
// its json sink and its derived field list.
var (
	marshalJSON = fields.MarshalJSON
	sortedKeys  = fields.SortedKeys
)
