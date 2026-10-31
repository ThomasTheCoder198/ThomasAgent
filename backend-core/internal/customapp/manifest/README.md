# App manifest

## Purpose

Holds core's generated copy of the App manifest schema. Parsing and extra validation rules are implemented in task 3a.1-3.

## Entry points

- `app-manifest.schema.json` — copied from `contracts/app-manifest.schema.json` by `task gen` for core to embed.

## Dependencies

- Uses: the authoritative schema in `contracts/`.
- Used by: the Custom App manifest validator (task 3a.1-3).

## Run & test

From the repository root:

```bash
task gen
task test:contracts
```

## Conventions

Edit the contract schema and regenerate; never edit this copy. The schema drift test belongs to task 3a.1-3.

## Common failures

- Schema copy differs from the contract → run `task gen`.
