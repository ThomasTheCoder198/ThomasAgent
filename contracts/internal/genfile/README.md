# Generated-file output

## Purpose
Formats and writes the files of the contract generators. It knows nothing about any catalog.

## Entry points
- `WriteAll(outputs)`: writes each content to its path, creating directories; an empty path is skipped. Used by `cmd/errorcodegen` and `cmd/permissiongen`.
- `FormatGo(source)`: gofmts generated Go source. Used by both Go renderers.
- `FilePerm`: the mode of generated files, also used by `cmd/apptokengen`.

## Dependencies
- Uses: the Go standard library.
- Used by: the contract generators behind `task gen`.

## Run & test
```bash
task gen
task test:contracts
```

## Common failures
- `gofmt generated code` error → a renderer emitted invalid Go → check the renderer's golden test.
- Output write failure → check destination permissions.
