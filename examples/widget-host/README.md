# Widget host example

## Purpose
A small cross-site host page for checking the public widget loader and iframe.
No operator cookies or secrets are needed; the widget key is public.

## Entry points

- `index.html`: cross-site loader/frame host, configured with public `key` and optional `widgetOrigin` query parameters.

## Run & test
From the repository root, in two terminals:

```sh
task widget:host
task widget:host:blocked
# Equivalent commands:
python -m http.server 8300 --bind 127.0.0.1 --directory examples/widget-host
python -m http.server 8301 --bind 127.0.0.1 --directory examples/widget-host
```

Enable a widget with allowed origin `http://127.0.0.1:8300` and open
`http://127.0.0.1:8300/?key=wk_YOUR_PUBLIC_KEY`.
The same URL on port 8301 must be blocked by the frame's CSP and return 403.
Keep the host IP as `127.0.0.1` and widget host as `localhost`: this tests real
third-party framing. Default widget origin is `http://localhost:8085`; override
with the optional `widgetOrigin` query parameter (HTTP/HTTPS origins only).

## Dependencies
Python's static HTTP server and core's separate widget listener. Build core with
the Compose configuration, whose named build contexts include widget/ and the
generated shared error codes. For local Go builds run `task widget:build` first.

## Verify
Open Chat, inspect the frame's CSP and hashed JS/CSS network requests. On port
8301 inspect the console for a frame-ancestors violation. This example does not
send messages or call an LLM.
