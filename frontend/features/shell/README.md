# features/shell

## Purpose

The workspace frame (Editorial Trust, `ifixai.ai-design.md` "Layout & Spacing" and "Navigation"): the sidebar (brand, org
switcher, new chat, nav, recents, owner plate with the settings menu), its desktop icon
rail, the mobile drawer, page headers, empty states and the route status pages.

## Entry points

- `Sidebar.tsx` — presentational; a 256px (`w-64`) surface with a hairline right border, folding to a 64px icon rail through the `group/shell` `data-collapsed` variant. Rows are 40px (44px below md); the current page is a sand `sidebar-accent` fill with no outline, a violet icon and a 3px violet bar that slides between rows (`NavGroup` scopes it per sidebar). New chat is the primary `Button` (a link). The `org` slot renders the org switcher (`features/orgs`) under the brand.
- `ShellFrame.tsx` + `useSidebarRail.ts` — below `md` the same sidebar opens in a left shadcn `Sheet` (named by `shell.nav`, closes on navigation and on any link inside it); pages without their own header get a 56px top bar with the menu button and the brand. On desktop the rail toggle (button or Cmd/Ctrl+B) is persisted in the `thomas_sidebar` cookie (`sidebar-state.ts`) so the server renders the right width.
- `shell-menu.ts` — context for `MenuButton` / `CollapseButton`; `pageOwnsHeader()` lists routes whose header carries the mobile menu button (chat, agents, orgs, settings, usage, tools).
- `MenuButton.tsx` — opens the drawer; renders nothing outside the shell.
- `UserMenu.tsx` — shadcn `DropdownMenu` on the sidebar's settings button: theme and language radio items (`features/preferences`) and sign out. A failed sign-out toasts and stays; an expired session counts as signed out.
- `NavLink.tsx` — `aria-current` from the live pathname (layouts persist across navigations).
- `RecentsList.tsx` + `recents.ts` — the Recent rows (client): the server's list plus the conversations the chat surface announced with `announceRecent` (a `window` event) since the page was drawn, announced first; a conversation the server list already has keeps the server's row. The workspace layout stays mounted when the org changes, so the list follows the live org (`features/orgs/useLiveOrgId`, given the layout's `orgIds` through `Sidebar`'s `recentsOrgIds`): while it is the server's org the server's first page is used, otherwise (and when returning to the server's org after leaving it) `RecentsRows` remounts without `initial` and `useCursorList` fetches page one for the live org; the empty note stays hidden while that fetch runs. The org switcher also writes the org cookie and re-renders the layout, which hands the list a new server org. A new chat's first answer announces it, so the list shows it with no navigation and no server refresh (a refresh re-renders the chat route and drops a run still going in the tab). `sidebar-style.ts` holds the row style shared with the nav rows. `removed-recents.tsx` — the ids of conversations deleted in this tab: `ShellFrame` provides them above the sidebar, because the drawer mounts a new list on every opening from the page load's rows and a server refresh would drop a run still going.
- `RecentRow.tsx` — one Recent row and its delete flow. A red `Trash2` ghost button (`icon-sm`, 44px below md) sits beside the link, never inside it, with an `aria-label` naming the conversation; it shows on row hover and focus-within, and stays visible at 70% opacity where there is no hover (`pointer-coarse:` / below md). The link of a row that is not current keeps its hover fill while the pointer is over the button (`group-hover/recent`, since the button is not inside the link). It appears for the viewer's own rows (`recentCreator` is undefined; needs a `viewerId` and an org) and for others' rows only with `conversations.delete` (`useCan`; the admin holds it). Click opens `components/ConfirmDelete` (an AlertDialog; Cancel has focus, Delete is `--destructive-solid` with a spinner and the dialog stays until the request settles). On 204 `RecentsRows` drops the id from the list (kept in `removed-recents.tsx`, so a later page, an announcement or a reopened drawer cannot bring it back), a success toast shows, and if `/chat/<id>` is the open route the viewer goes to `/chat` (a new chat). A failure toasts the catalog error and keeps the row. API: `deleteConversation` in `features/chat/api.ts`.
- `PageHeader.tsx` — Newsreader page title, muted description, actions (under the title below sm), `max-w-5xl` with 16/24/32px gutters.
- `EmptyState.tsx` — centred: a 32px icon in a 48px circle (`line` tints it, `icon` overrides the line's glyph), a title, a muted body (max 56ch), optional action.
- `RouteStatus.tsx` — route boundaries: `loading` is a Skeleton shaped like a page (announced through a `role="status"` node), `error` is a retryable service error with the `requestId` in mono, `notFound` is the 404 with a way back. Root and workspace variants share one copy.

## Dependencies

- Uses: `components` (`LineBadge`, `LineDots`, `lineIcons`), `components/ui` (Sheet, DropdownMenu, Button, Skeleton), `features/preferences`, `features/auth`, `lib/useNotify`, `hooks/useMediaQuery`.
- Used by: `app/(workspace)/layout.tsx`, workspace pages and the KB / chat / agent headers (`MenuButton`, `pageOwnsHeader`).

## Run & test

```bash
npx vitest run features/shell
npm run e2e -- e2e/agents.spec.ts   # includes the rail collapse test
```

A conversation with an empty title shows the `shell.untitled` label in the Recent list, so the link has a visible and an accessible name.

## Common failures

Tools list, App detail and MCP detail supply their own PageHeader and therefore belong to the `/tools` header prefix. The shell must not add a second mobile menu on those routes; ShellFrame tests cover all three.

- The delete button overlaps the title -> a deletable row reserves `pr-10` (`max-md:pr-13`) for it; keep that padding with the button.
- Long recent titles wrap -> each title is `truncate` with a `title` tooltip; keep the grid `1fr auto`.
- A menu is clipped in the rail -> never add `overflow-hidden` to the sidebar `aside`; labels already turn `sr-only`.
- The drawer shows the full sidebar even when the rail is folded -> expected: the Sheet portals out of `group/shell`, so the rail variants do not apply there.
- Two menu buttons on a phone -> a page header with its own `MenuButton` must be listed in `pageOwnsHeader()`, otherwise the shell bar adds one.

## FB-5b changes

- The nav drawer is frameless (`SheetContent chrome="none"`, `min(85vw, 20rem)`); `DrawerClose` renders the X in the sidebar header only inside the drawer (context set by `ShellFrame`).
- `RecentsList` loads 20 at a time (`recents-server.ts` first page, `fetchRecentsPage`); `PageHeader` clamps titles to two lines with a `title`.

Shared `Breadcrumb` renders muted caption ancestor links with ChevronRight separators, focus rings and 44px mobile targets. Tools, Agent and KB detail headers use it.

## Recents: one list, scoped by permission (RBAC F1)

There is no "Của tôi | Tất cả" toggle and no `owner` parameter. `RecentsList` shows what `GET …/conversations` returns: core scopes it by the viewer's permissions (the admin: everything; `conversations.read`: everything except the admin's; otherwise only their own) and never refuses it. A row the viewer did not create (`recentCreator`, built on `chat/view-only`) gets a quiet `text-caption` secondary line under the title: the creator's display name, or "Khách widget" / "MCP" for a widget or MCP conversation ("Người khác" when a name is empty). Opening it shows the existing read-only chat view. `toRecentItem` is the single wire-to-row mapper for the server's first page and the client's later pages; rows announced by the chat surface carry no creator because the viewer just made them. `Sidebar` passes `user.id` as `viewerId`.
