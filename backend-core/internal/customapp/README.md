# Custom Apps

## Purpose

Owns the Custom App contract integration in core. This task adds only the generated manifest schema; registry services and runtime calls follow in later M3a tasks.

## Entry points

- `manifest/` — generated schema copy and, from task 3a.1-3, manifest validation.

## Dependencies

- Uses: schemas and developer contract in `contracts/`.
- Used by: the App registry and tool runtime in later M3a tasks.

## Run & test

From the repository root:

```bash
task gen
task test:contracts
```

## Common failures

- Generated schema is stale → edit the source in `contracts/` and run `task gen`.
