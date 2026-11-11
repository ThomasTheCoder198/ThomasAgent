# sample-app/src/sample_app

## Purpose

Runnable reference implementation of the Custom App contract (JWT verification, clock and notes tools).

## Entry points

- `auth.py`: `Unauthorized`, `TokenVerifier`.
- `constants.py`.
- `main.py`: `create_app`.
- `notes.py`: `EchoInput`, `NoteInput`, `NoteStore`.
- `settings.py`: `Settings`.

## Dependencies

- Uses: The reference integration package and its pinned Python dependencies.
- Used by: Root sample integration tasks and its Docker image.

## Run & test

```bash
task lint:sample-app
task test:sample-app
```

## Conventions

Synthetic data only. The parent README documents startup, authentication and tool policy.
