# features/members

## Purpose

The Members section of Settings (RBAC C4): the org's members and pending invitations, the invite and edit dialogs, and the permission matrix. Core is the authority on every rule here (spec `2026-12-05-rbac-members-design.md` §5.3, §5.4, §7, §8); the UI only hides, locks and explains.

## Entry points

- `MembersSection.tsx` — mounted by `features/settings/components/MembersSlot.tsx`, the Settings → Members tab (admin, or a member with `members.read`). Takes `orgId` and `selfEmail` (the signed-in member's email; null for the admin, who has no member row).
- `MembersTable.tsx` — shadcn Table over `usePagedList` (cursor pages, server-side `q` search, skeleton rows on the first load only, Pager). Below md the status and permission summary fold under the email; there is no sideways scrolling.
- `MemberActions.tsx` / `row-actions.ts` — the row menu. `actionsFor` decides what a row offers: nothing on the actor's own row (matched by lower-cased email, since the DTO has no `userId`) or on a holder of permissions the actor lacks; Resend for `invited` and `expired`; Copy login link only for an unexpired invitation with `emailStatus=not_configured`; remove asks first (`ConfirmDelete`, destructive button).
- `MemberDialog.tsx` — invite (email, presets, matrix) and edit (matrix only). `MEMBER_ALREADY_EXISTS` and `MEMBER_IS_PLATFORM_ADMIN` become errors on the email field; `FORBIDDEN` and the rest are toasts (`lib/notify.ts`).
- `PermissionMatrix.tsx` / `matrix.ts` — groups x actions from `lib/permissions/catalog.gen.ts` (nothing hand-copied). `matrix.ts` is pure: `toggle`, `lockOf`, `presetSet`, `presetFor`, `presetAllowed`, `isWithin`.
- `api.ts` / `contract.ts` — typed calls on the generated OpenAPI types; `form.ts` — validation and core's field errors.

## Behaviour worth knowing

- The matrix keeps the cells the person ticked (`chosen`) and shows `normalize(chosen)`. A cell is locked on while another tick requires it (a group's read, `chat.use` → `agents.read`, `agents.update` → KB and tools read). A delegated actor's cells outside their own set are locked, and so is a preset that is not a subset of their set. Locked cells use `aria-disabled` rather than `disabled`, so they stay focusable and the tooltip with the reason opens for keyboard users; the reason is also in `aria-description`.
- One DOM tree reflows with CSS: a column grid from md, and per-group rows of labelled toggles below it (44px targets).
- Core's `status` is used as is (`expired` arrives from the server). Resend's success toast follows the returned `emailStatus`: `not_configured` says the invitation was renewed but no mail was sent.
- The login link is `<web origin>/login`. Core's API exposes no URL, and the origin is the web app's own, which is what `CORE_PUBLIC_WEB_URL` is for the same deployment.
- Invites and resends send the UI locale, which core uses as the email language (spec §7.3).
- The form requires at least one permission even though core accepts an empty list: a member with none can do nothing.

- A new search keeps the table mounted: `usePagedList(…, resetKey)` returns to page one and leaves the old rows (dimmed, `aria-busy`) until the answer arrives. Keying the table on the query used to flash a skeleton table for every search (F2 glitch).

## Dependencies

- Uses: `lib/permissions` (catalog, `normalize`, `useAccess`/`useCan`), `hooks/usePagedList`, `components/ui` (Table, Badge, Dialog, AlertDialog, DropdownMenu, Checkbox, Tooltip, Skeleton, Field, SearchField), `features/knowledge-bases/components/ConfirmDelete`, `lib/useNotify`.
- Used by: `features/settings` (MembersSlot).

## Run & test

```bash
cd frontend && npm run test -- features/members mock-core
```

## Common failures

- A member sees the section but no Invite button → they lack `members.create`; correct.
- Edit or remove missing on a row → it is the actor's own row, or holds codes the actor lacks.
