# e2e

## Purpose

Playwright suites for the web app. The default suites run against the fake core (`mock-core/`), which every spec shares;
`real-core.spec.ts` (`@real`) runs against the real stack (see `real-core.README.md`). It holds no unit tests: those sit
next to their code.

## Entry points

- `chat-notifications.spec.ts`: background tool-source failures on mount/focus/visibility stay inline with catalog text and request ID, recover without a toast, and do not block sending. User-triggered failures retain closeable, auto-dismissing error toasts. Set `FB12_SCREENSHOT_DIR` for 1280/390 light/dark captures.

- `connect-refresh.spec.ts`: isolated org pending-to-ACTIVE account simulation through a stubbed connect popup,
  source-aware Composio/MCP failures, button replacement without a new message, polling termination and
  stored conversation reload. Both themes at 390/1280, with console/network assertions and screenshots in
  Playwright's per-test output directory.

- `composio-agent-chat.spec.ts`: isolated-org source enablement/count/save/reload, non-ok disabled selection,
  composer count, mixed blue MCP/orange Composio live stations, exact Composio metadata and stored warning shape,
  collapsed and expanded warning persistence; 390/1280 light/dark captures and clean console/network checks.

- `composio.spec.ts`: a new org and a scoped mock reset per test; no key input (the key is the platform's), search and one-click Connect, tool refresh, default policies and their persistence, Disconnect behind a confirmation, the unavailable retry and the not-configured notice. Screenshots and an overflow check at 390 and 1280, with clean console/network assertions on the main flow.

- `mcp-agent-chat.spec.ts`: isolated Agent/server setup, MCP source save/reload, composer total, scripted MCP
  success/unavailable and reloaded status; asserts the exact `{label, key}` wire and stored payload, and the
  verbatim localized label with the server name after settle/reload. 390/1280 light/dark captures with console/API assertions.

- `tool-widgets.spec.ts`: scripted declarative widgets through chat; table truncation/keyboard scrolling,
  safe links/images and escaped strings, chart data, unknown/invalid summaries, connect countdown/expiry,
  keyboard activation and a stubbed new tab with no opener; 390/1280 light/dark
  screenshots with clean console and API network assertions. No global mock reset is needed.

- `mcp-servers.spec.ts`: registration, missing credentials, secret, test, refresh, policy, changed-tool review, missing tools, delete, unreachable status and OAuth return feedback. Per-project mock resets; 390/768/1280 light/dark captures; console/network assertions on CRUD.

- `helpers.ts` — `signIn`, the run timeouts, and the helpers that keep specs independent: `apiSession`, `Cleanup`, `createTestAgent`, `pickAgent`, `expectParked`, `storedRunStatus`, `chatIdOf`.
- `parked-stop.spec.ts` — Stop on a parked approval and the tool chip; the real two-tab Stop race (A allows, B presses Stop on the closed sign: 202 `resumed`, a toast with the response's request id, the final state).
- `agent-tools.spec.ts` — the Agent Tools tab: enable an App, stored selection after a reload, unsaved-change guard, field errors.
- `title-refresh.spec.ts` — a new chat's title in the header and Recent as soon as its first answer ends.
- `real-core.spec.ts` + `real-core.README.md` — the real-stack suite (`REAL_CORE=1`).

## Dependencies

- Uses: the app on `WEB_BASE_URL` (default `http://localhost:3000`) and, through it, the fake core on `:8787` (`mock-core/README.md`).
- Used by: `npm run e2e`, the review of every UI task.

## Run & test

Start the app and the fake core together and leave it running (stop it with Ctrl+C):

```bash
npm run dev:mock        # mock core :8787 + next dev :3000
```

Then, from `frontend/` in another terminal, with the mock owner of `mock-core/README.md`:

```bash
CORE_AUTH_OWNER_EMAIL=owner@thomas.local CORE_AUTH_OWNER_PASSWORD=metro-wayfinding \
  npx playwright test e2e/parked-stop.spec.ts e2e/agent-tools.spec.ts
```

PowerShell: `$env:CORE_AUTH_OWNER_EMAIL='owner@thomas.local'; $env:CORE_AUTH_OWNER_PASSWORD='metro-wayfinding'; npx playwright test …`.
Playwright does not start the servers (`playwright.config.ts` has no `webServer`). Both projects (`desktop`, `mobile`) and
different spec files run in parallel against the one fake core. A cold `dev:mock` compiles each route on first use; `signIn`
and the 15 s `expect` timeout absorb that, and the specs wait on UI state and API answers, not on timers.
`parked-stop`, `agent-tools` and `title-refresh` are proven independent (5 cold and 5 warm runs, both projects in parallel).
The whole suite is not: with every spec at once on a loaded machine some of the older specs time out, and they pass when
rerun, so run the full suite as `npx playwright test --workers=2`.

## Conventions

- Use `capturePage` from `helpers.ts` for captures that may overlap hydration. Playwright's default caret hiding writes inline styles onto every input/textarea, including the Radix Switch checkbox, and can cause false hydration warnings. `widget-hydration.spec.ts` holds Next client scripts during a real Widget-tab capture and verifies unchanged control styles, clean hydration and a working greeting field. Run with `REAL_CORE=1 E2E_ORG_ID=… E2E_WIDGET_AGENT_ID=… npx playwright test e2e/widget-hydration.spec.ts --workers=1` against an existing widget.

- Specs share one fake core and run in parallel, so a spec never relies on state another spec could change. A test that changes an Agent's tool selection creates an Agent of its own (`createTestAgent`) and picks it in the chat (`pickAgent`). A test that needs seeded data back uses the scoped resets (`POST /__mock/reset?agent=…|catalog=1|budget=1|jobs=1`). Do not call the unscoped `POST /__mock/reset` from a spec: it wipes the Agents, conversations and Apps of every spec running at the same time.
- Everything a test creates (Agents, Apps, extra tabs) is registered with `Cleanup.add` as it is created and removed in `afterEach`, so a failed test leaves nothing that breaks the next one.
- After a save, wait for the save's own response (`waitForResponse`) before reloading; after a send that parks, wait for the stored run to be `awaiting_approval` (`expectParked`) before pressing Stop.
- A race is played for real with two pages of one browser context, not by faking an error response: the mock answers like core (Stop is idempotent: 202 with the stored status for a known run, 404 only for an unknown id).

## Common failures

- `ERR_CONNECTION_REFUSED` on `localhost:3000` → `npm run dev:mock` is not running → start it.
- Login stays on `/login` → `CORE_AUTH_OWNER_EMAIL` / `CORE_AUTH_OWNER_PASSWORD` are not the mock owner's → use the values above.
- A switch is "not checked" after a reload → another spec saved the same Agent's tools → give the test its own Agent (`createTestAgent`).
- A parked Stop shows no "Stopped" → it was sent before the run parked → `expectParked` first.

`chat.spec.ts` verifies the live newest-step view, the Details toggle and its expanded trail, and removal of thinking status when approval pauses the run. It does not depend on observing a brief inter-step status alongside a hidden completed step.

The stored-conversation case scrolls the recents sentinel until the seeded conversation is loaded, so chats created by earlier specs can push it beyond the first page. The Composio case checks that the tab offers no removal control (the platform owns the key) and that the six meta tools share one page under readable titles.

Tools source rows are selected by source name; Tools/App and MCP detail navigation is verified through the shared Breadcrumb nav. MCP returns directly to the MCP index tab. FB-11 screenshots use `FB5C_SHOTS` to stay under the task evidence directory.
