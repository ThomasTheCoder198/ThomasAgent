# Visitor context

## Purpose

Carry the verified widget visitor alongside trusted tenant context for HTTP requests and worker runs.

## Entry points

- `With` / `From`: attach/read visitor id and widget id.
- `Hash`: the audit `vidHash`, instead of the raw visitor id.

## Dependencies

- Uses: Go standard library and `github.com/google/uuid`; visitor identity types are defined here.
- Used by: public widget/chat services, chat workers and conversation/run repositories.

## Run & test

```bash
cd backend-core
go test ./internal/platform/visitorctx -count=1
```

## Conventions

The public service supplies verified identity; the worker restores it from the trusted job. Never take it from a model or request body. Repositories require the conversation's user or visitor owner as well as its tenant.
