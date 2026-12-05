# convaccess

## Purpose
Decides whether the acting principal may go beyond their own conversations (read or delete other people's, spec §6.2).
It owns no ownership rule: the conversation, inspector and attachment services still check the owner, and call this
only to learn if a permission code widens the check. It does not hide the admin's conversations; the repository SQL does.

## Entry points
- `Holds(ctx, principals, code)` — true only for a present principal holding `code` (the admin holds all).
- `Lacks(ctx, principals, code)` — true only for a present principal missing `code`.

## Dependencies
- Uses: `membership/model` (Principal), `platform/permission`, `platform/visitorctx`, `platform/mcpcaller`.
- Used by: `conversation/service`, `inspector/service`, `attachment/service`.

## Run & test
```bash
cd backend-core && go test ./internal/platform/convaccess/...
```

## Conventions
- A nil reader, a widget visitor, an MCP key or a context with no principal has no principal: `Holds` is false.
  Public routes can therefore never reach another owner's rows through these helpers.

## Common failures
- A member sees only their own conversations → they lack `conversations.read`, or the service was built without a reader.

- `IsMember` (RBAC B6) is true for a present principal that is not the platform admin. The chat service uses it to refuse a member's `modelId`; `Lacks(usage.read)` is what hides money (the conversation, inspector and chat services).
