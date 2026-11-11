# tests/unit/parsing

## Purpose

Parser unit fixtures and regressions for document blocks, conversion, HTML/Office files and page sizes.

## Entry points

- `fixtures.py`: `datalab_tree`, `grouped_tree`.

## Dependencies

- Uses: `thomas_ragx.parsing`, pytest and injected parser fixtures.
- Used by: The ragx unit test suite.

## Run & test

```bash
cd ragx
uv run ruff check tests/unit/parsing
uv run pytest -q tests/unit/parsing
```

## Conventions

Fixtures are synthetic; parser tests should avoid live provider calls.
