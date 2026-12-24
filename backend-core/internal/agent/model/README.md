# Agent model

## Purpose
Domain types of agents and the field limits that mirror the `agents` table CHECK constraints. No I/O.

## Entry points
- `Agent`, `AgentInput`, `AgentPatch` (`agent.go`); `Agent.Apply` turns a patch into a complete input, `NormalizeInput` trims and checks the stored limits
- `AgentInput.NewAgent` builds the unstored `Agent`; `IsOverridable`: the roles an agent may pin to its own model (`chat.default`, `chat.fast`, `vision`)

## Dependencies
- Uses: `llmprovider/model` (roles), `github.com/google/uuid`
- Used by: `agent/repository`, `agent/service`, `agent/dto`

## Run & test
```bash
cd backend-core
go build ./internal/agent/...
```

## Conventions
In `AgentPatch` a nil field is unchanged; in `ModelOverrides` a nil value removes that role's override. The `*MaxRunes` limits count characters, as Postgres `char_length` does.

## Attachment policy

`AttachmentPolicy` (`auto`, `always_extract`, `native_when_supported`) says how the Agent reads attached images (M5 R8). `NormalizeInput` turns an empty value into `auto` and refuses any other unknown value as `VALIDATION_FAILED` on `attachmentPolicy`; `Apply` keeps the stored value unless the patch carries one. The values mirror the contract enum and the CHECK of migration `20261122000002`.
