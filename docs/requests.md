# Requests

Templates build the whole `<request>`, and the Go HTTP client performs it. There is no `curl`. An embedded `jq` engine ([gojq](https://github.com/itchyny/gojq)) shapes the response, so no `jq` binary is necessary. The response can be JSON, CSV, YAML, XML or text: see [Body formats](body-formats.md). To send requests through your own program instead, see [Transports](#transports).

```xml
<run>
	<request method="GET">
		<url><value name="var.base_url"/><value name="entry.path"/></url>
		<query from="entry.query"/>
		<header name="Accept">application/json</header>
		<if test="var.token"><header name="Authorization">Bearer <value name="var.token"/></header></if>
		<response jq="var.filter"/>
	</request>
</run>
```

| Element | Notes |
|---------|-------|
| `method=` | HTTP method (template). Defaults to `GET`. |
| `<url>` | The request URL (template). |
| `<query from="path">` | Pull a map of params from a context path (e.g. `entry.query`). |
| `<query><param name="k">v</param></query>` | Explicit params. Empty values are dropped. An enclosing `<if test=>` gates the params it wraps. |
| `<header name="H">v</header>` | A header (value is a template). An enclosing `<if test=>` gates the headers it wraps. |
| `<body>` | Request body (template); omit for no body. |
| `cache=` | How long a stored answer stands in for a send: `5m`, `1h`, or seconds. See the end of this page. |
| `<response jq="program"/>` | Shape the decoded body with a jq program. See below. A `<response/>` with no `jq=` pretty-prints a JSON body instead. Leave `<response>` out to return the raw body verbatim (diffs, READMEs, ...). |

`jq=` is a template, like `<url>` and `<body>`. What you write selects one of three forms.

| You write | It means |
|-----------|----------|
| `jq=".[] \| .name"` | The jq program itself. |
| `jq=".[0:{{ .flag.limit }}]"` | A template. It renders against this invocation's context, so the program depends on the flags this run was given. |
| `jq="var.filter"` | A bare dotted name is a context path. It must name a string, and that string is the program. A path that names nothing, or names anything but a string, fails the run. |

The path form keeps a long program out of the attribute. The var it names renders against this run's flags too, so both of these answer to `--limit`.

```xml
<vars>
	<var name="filter">.[0:<value name="flag.limit"/>]</var>
</vars>
...
<response jq="var.filter"/>
<response jq=".[0:{{ .flag.limit }}]"/>
```

One property keeps the forms apart. A jq program almost always opens, a digit or an operator, and a context path starts with none of those. A bare builtin is the exception: `jq="length"` reads as a path and fails, so write `jq=". | length"`.

The shaped body is what the leaf prints, `--format=raw` included. jq runs before every presentation layer, and never as part of one.

**A `jq=` program reads the decoded body, in any format.** `decode=` on the `<run>` names the format, and a response with none follows its `Content-Type`. See [Body formats](body-formats.md). The result of the program is JSON. So `<run decode="csv">` plus `jq="map(select(.state == &quot;open&quot;))"` filters the rows of a CSV response.

**A body that no format reads fails under `jq=`.** The request names no `decode=`. The `Content-Type` names no format. The body is not JSON. The error shows the start of that body. The excerpt usually reveals an SSO login page or a proxy error.

Without `jq=`, such a body passes through unchanged.

A status of 400 or more prints the body to stderr and exits non-zero, like `curl -f`. The root `<run>` usually holds the shared request. A leaf's own `<run>` overrides it, for example with a `POST` or a raw-body download.

`allow-status=` names the error statuses that are an answer instead of a failure. The body then reaches the caller with exit code 0, and a step stores it at `.result.<name>` as any other step output.

```xml
<steps>
	<step name="primary">
		<run><request allow-status="404"><url><value name="var.api"/>/a/<value name="arg.id" as="urlpath"/></url></request></run>
	</step>
	<step name="fallback" when="{{ not .result.primary.id }}">
		<run><request><url><value name="var.api"/>/b/<value name="arg.id" as="urlpath"/></url></request></run>
	</step>
</steps>
```

Take one lookup that may miss, followed by a second lookup on the same id. The list accepts `404` or `404,410`, and every entry must be in the 400 to 599 range. It needs the built-in client, because a `<transport>` program reports an exit code rather than a status. A request that asks for both fails and says so.

`cache=` keeps the answer to a request, so the next run within that time sends nothing. Use it for a large body that changes slowly and that several commands read.

```xml
<run><request cache="5m"><url><value name="var.api"/>/updates</url><response jq="var.filter"/></request></run>
```

- **The rendered request is the key**: the transport, the method, the URL, the headers and the body. Commands that render the same request share one stored body. A different token reads a different one.
- **The body is stored before `<response jq=>` shapes it.** commands can therefore shape one stored body in multiple ways.
- **Only a successful answer is stored.** A request cannot take `cache=` together with `allow-status=`, or under a `<stream>`.
- **`--no-cache` sends the request anyway**, and stores the fresh answer. `--verbose` says when the cache answered.
- **The bodies sit in the user cache directory**, under `api-cli/responses`, in files that only the user can read. A body past its time is removed on the next store.
- The value is a duration or a number of seconds.
