# prompt-router

Prompt requests often arrive with prefixes that encode intent (`code:`, `summarize:`, and so on). This router maps those prefixes to named handlers, keeps the decision visible, and returns the handler output over a small HTTP API. It is intended for experiments where the routing policy should be inspectable rather than hidden in a larger gateway.

## Behaviour

- Rules are read from an INI-like file: `prefix = handler`.
- The longest matching prefix wins; `*` is the fallback when nothing else matches.
- Equal-length prefixes keep file order, so the first declared rule wins.
- Built-in handlers are `echo` and `upper`.
- Set `PROMPT_ROUTER_UPSTREAM` to register `upstream`, an HTTP client handler that POSTs `{"prompt": ...}` to that URL.
- Decisions are logged to stderr with prompt length, prefix, handler, match state, and reason.
- Empty prompts return `400`; unmatched prompts return `404`; unknown handlers return `422`.

## Usage

```ini
# routes.ini
code: = upper
summarize: = echo
* = echo
```

```sh
go run . serve --rules routes.ini --addr :8080
curl -s http://localhost:8080/route -H 'content-type: application/json' -d '{"prompt":"code: reverse a list"}'
```

```json
{"decision":{"prefix":"code:","handler":"upper","matched":true},"output":"CODE: REVERSE A LIST"}
```

## Caveats

- Matching is case-sensitive and literal; there are no regular expressions.
- Rules are loaded at startup, so edits require a restart.
- The upstream handler has a 10 second client timeout and a 1 MiB response limit.
- The service has no authentication layer; bind it to a trusted interface.

## Tests

```sh
go test ./...
```

Source: https://github.com/epnpa/prompt-router
