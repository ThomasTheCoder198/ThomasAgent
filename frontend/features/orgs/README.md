# features/orgs

## Purpose

The operator's organizations as the web app shows them: the org plate on the sidebar sign, the org menu, and the
create / settings dialogs. Core owns the data; ragx is provisioned by core, never by the browser.

## Entry points

- `contract.ts` — `Organization`, `RagxStatus`, `ORG_PATHS`, `CURRENT_ORG_COOKIE` (`thomas_org`), `ORG_NAME_MAX_LENGTH`, `PLATFORM_ORG_ID`, `ORG_DELETION_POLL_MS`, `orgHome(id)` and `validateOrgName(raw)` (mirrors core: trimmed, 1-200 characters, no control characters).
- `current.ts` — `resolveCurrentOrg(orgs, pathOrgId, cookieOrgId)` and `orgIdFromPath(path)`.
- `server.ts` — `listOrganizations()`, `getOrganization(id)` and `getCurrentOrg()` for server components (`server-only`). `getCurrentOrg()` resolves the org the business pages (`/chat`, `/agents`, later `/settings`) talk to and returns `{ org, orgs, failed, requestId? }`: `failed` is a 5xx or an unreachable core, never "no org".
- `NoOrgState.tsx` — what a business page shows when the operator has no org yet. `CreateOrgButton.tsx` — its action (also used by the Jobs page and the Settings org tab): the switcher's create dialog, platform admin only.
- `api.ts` — `createOrganization`, `updateOrganization`, `retryOrganization` (each resolves to the org's state).
- `OrgPlate.tsx` — the org switcher (a `DropdownMenu`) and its menu; `OrgDialog.tsx` — `mode="create" | "edit"`; a save always ends with `router.refresh()` (create also pushes to the new org), because the workspace layout that lists the orgs stays mounted across navigations; `useLiveOrgId.ts` — the one hook the plate, the Knowledge Base nav link and the Recents list share (URL org, else the last one seen, else the server org; a changed server org, which the switcher causes by writing the cookie, outranks an org seen earlier in the URL); `actions.ts` — the `switchOrg(orgId, target)` server action behind the switcher; `OrgStatusDot.tsx` (also `OrgStatusLine`, the dot with its word); `OrgAvatar.tsx` (the initial roundel, shared by the plate and the menu rows).

## Switching org

Picking an org in the menu calls `switchOrg(orgId, target)` (`actions.ts`, a server action). `target` is one of a closed set (`SwitchTarget`: `chat` or `knowledge-bases`), never a client URL, so there is no open redirect: `chat` goes to `/chat` (a new conversation in the picked org), `knowledge-bases` to `orgHome(id)`. `switchTargetFor(pathname)` keeps the operator in the Knowledge Bases section (`/orgs/...`, `/knowledge-bases`) and sends everything else to a new chat. The action reads the org from core first (an unknown, soft-deleted or `deleting` org is refused with `{ ok: false, requestId? }` and a `orgs.switchFailed` problem toast), writes `thomas_org` with the options `proxy.ts` uses too (`CURRENT_ORG_COOKIE_OPTIONS`), then `redirect`s. A cookie write in an action makes Next re-render the layouts, so the plate, the Knowledge Base link, the Recents and the chat page (`getCurrentOrg` reads the cookie) all follow the new org. The client sees `redirect` as a rejection carrying a `NEXT_REDIRECT` digest while the router already navigates; `OrgMenuList` ignores that and closes the menu. While the call runs the menu stays open with a spinner on the picked row and the other rows disabled; picking the current org just closes the menu.

## Current-org rule

Path (`/orgs/{id}/...`) -> the `thomas_org` cookie (set by `proxy.ts` whenever a page under `/orgs/{id}` is opened) -> the
first org. An id that is not in the operator's list is ignored. This is memory for the UI, never authority: core
re-checks the org on every request.

## The plate and the dialogs

- A switcher row on the sidebar under the brand: an initial roundel, the org's name, a status dot and a chevron. On the folded icon rail it shrinks to the roundel.
- The menu lists every org with its status, then _Org settings_ (current org) and _New organization_. Core's UI never links to the ragx admin UI (`/ui`, model settings): it is a separate surface (owner decision P14, reversed 2026-10-14). The KB screens under `features/knowledge-bases` are ragx's app surface inside core's shell and reach ragx only through the app proxy.
- Status dots: **ready** = solid `success`, **pending** = hollow ring, **failed** = `destructive`.
- The settings dialog shows the ragx provisioning line (label _Document search setup_, status dot and word, the error code, **Retry**) only when it needs attention: `pending`, `failed`, settings not yet synced, or right after a Retry. A ready, synced org shows no status line.
- The settings dialog's **Save** stays disabled until the draft differs from the saved org (trimmed name, external parsing); reverting the edit disables it again, so an unchanged form never sends a PATCH (owner, 2026-10-14). Create mode is always submittable and validates on submit.

## Outcomes

Every mutation reports through `useNotify`: a success toast for a create or save (`orgs.created`, `orgs.saved`), followed by a problem toast (`orgs.errors.notReady`; the ragx error code stays in the dialog and the org's station) when the org is not ready and synced; a Retry gets its success toast (`orgs.retried`) only when the org comes back ready; a failed call toasts the catalog message for its code (request ID for 5xx). A taken name stays a field error, with no toast.

## Synchronous provisioning and Retry

Core provisions into ragx during create / provision, so the answer already carries the real state. The settings dialog
shows **Retry** when `ragxStatus !== "ready"` or `!settingsSynced`. A `pending` org is therefore stuck (a core
process died mid-call), and Retry is its way out. `POST /api/v1/orgs/{id}/provision` answers 200 with the real
state; the dialog shows it at once and calls `router.refresh()`. The UI never keys on the code `RAGX_UNAVAILABLE`.

## Dependencies

- Uses: `components/ui` (Dialog, DropdownMenu, Field / SwitchField, Input, Button), `lib/api`, `lib/useNotify`.
- Used by: `app/(workspace)/layout.tsx`, `proxy.ts`, the Knowledge Base surface (Task 7).

## Run & test

```bash
cd frontend
npx vitest run features/orgs proxy.test.ts
npm run dev:mock   # Công ty Demo (ready), Beta (failed), Gamma (stuck pending); "Acme !fail" creates a failed org
```

## Common failures

- The plate says "Organizations unavailable" -> core's `GET /api/v1/orgs` failed; the rest of the shell still renders.

## Org switcher menu look (owner 2026-11-11)

The menu panel overrides the shared ink border with the soft `--divider` hairline and has no padding of its own: a caption label, rows with an initial roundel (ink-filled for the current org, no check mark) over name and status line, and the actions in a `bg-sidebar-accent/60` footer band on the cream `--popover`. The tint, not a separator line, divides the footer from the list. Other menus keep the shared panel.

## Org switcher paging (FB-5b)

`getCurrentOrg` returns the first 5 orgs and `orgsNext`; `OrgMenuList` continues with `useCursorList` as the menu scrolls (list `max-h-56`, no early margin) and shows a `q` search box once there is a second page. `known-orgs.ts` remembers orgs seen so `useLiveOrgId` and the plate accept an org past the first page.

Search uses the shared flat `SearchField` with an inline busy indicator and clear action. Query refreshes retain the previous rows until the new first page arrives; only the first load shows skeletons. Escape clears first, then closes; arrows from the field focus the first/last org. Whitespace-only edits do not refetch.

## Organization deletion

DeleteOrgDialog explains the API-configured restore window and permanent purge afterwards; the exact-name field, spinner and Sonner feedback remain. Soft-deleted organizations disappear from the active switcher and selection moves to another org. DeletedOrgsDialog is reachable from the same switcher footer: it uses the shared SearchField/PagedList/Pager, displays deletion and purge dates, and restores with a spinner and catalog-mapped notification. Purging rows have a non-actionable state. The switcher list remounts when refreshed server rows change so a restored org appears even if the menu is open. Generated core types are the source of truth. English and Vietnamese copy cover both dialogs.
