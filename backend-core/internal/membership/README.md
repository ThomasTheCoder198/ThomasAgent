# Membership

## Purpose
Org members and invitations (RBAC, spec `docs/superpowers/specs/2026-12-05-rbac-members-design.md` §5.4, §7): the admin or a delegated member invites people by email, edits their permissions, resends and removes them. Sign-in itself (Google, activation of invites) and the route labels arrive in later RBAC tasks; this domain owns the `org_members` table.

## Entry points
- `controller.MemberController`: `GET/POST /api/v1/orgs/:orgId/members`, `PATCH/DELETE …/members/:memberId`, `POST …/members/:memberId/resend`.
- `service.MemberService`: `List`, `Invite`, `UpdatePermissions`, `Remove`, `Resend`. The acting user comes from the consumer-declared `PrincipalReader`.
- `repository.MemberRepo`: org-scoped CRUD plus the system entry points `FindMembershipsAcrossTenants`, `FindInvitesAcrossTenants`, `ActivateInvitesAcrossTenants`, `CountMembershipsAcrossTenants` (filtered by authenticated identity only, never by client parameters).
- `model.Member`, `model.StreamInviteEmail` (`members.invite-email`), `model.InviteEmailPayload`.

## Dependencies
- Uses: `internal/platform/{permission,audit,jobs,pagination,postgres,config}`, `internal/auth/model`, `internal/errors`.
- Used by: `cmd/core` (container, routes). B7 (Google sign-in) and B3 (principal) call the repo's system methods.

## Run & test
```bash
cd backend-core
go test ./internal/membership/... -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestMembers_ -p 1 -count=1
```

## Conventions
- **Delegation** (`service/principal.go`): grant only permissions you hold; edit or remove only a holder of a subset of yours; never yourself; the platform admin is bound by none. Violations are `FORBIDDEN` with nothing written.
- **Stored permissions are normalized** (implied `read` and `requires` closure, sorted); unknown codes are `VALIDATION_FAILED` on `permissions`.
- **Invite** inserts the row, enqueues `members.invite-email` (payload `{memberId, locale}`, no address) and writes the audit row in one transaction. With `CORE_SMTP_HOST`/`FROM` unset (`config.Mail.Enabled()==false`) the row gets `email_status=not_configured` and nothing is enqueued. The stream has no consumer until B8; an unconsumed stream is harmless (the relay does not validate stream names).
- **Remove** deletes only the `org_members` row. If it was the user's last membership (soft-deleted orgs count, a restore brings them back), the user's sessions are deleted and `users.google_sub` is cleared in the same transaction. **The `users` row is never deleted**: `conversations.user_id` cascades from it.
- Writes to an org that is soft-deleted or purging hit the org deletion fence and fail (`ORG_DELETING` in the database); over HTTP `RequireOrg` answers first.
- Audit actor is the existing `owner` constant for every mutation, as the coordinator decided; B3's actor-from-ctx (plan D6) replaces it with `user:<uuid>`.
- Until B3, `cmd/core/interim_principal.go` builds the principal from the session user and, for a member, their active membership of the path org; B3's `PrincipalFrom` replaces it.
