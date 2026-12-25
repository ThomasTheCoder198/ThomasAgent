# features/settings

## Purpose

The Settings page (`/settings`), titled "Cài đặt" / "Settings" with tabs (see Tabs below). Its models tab: a model for each core role, for the platform default and for the org picked in
the sidebar switcher, plus the providers those models come from. Core owns the role rules and the data; this
module only edits them. Embedding and rerank belong to ragx and are not here.

## Entry points

- `app/(workspace)/settings/page.tsx` — resolves the visible tabs, loads `getSettingsData` (`server.ts`, admin only) and renders `components/SettingsTabs.tsx`; `?scope=org` (with an org) opens the models tab on the org scope, so a link such as `/settings?scope=org` still lands there.
- `tabs.tsx` — the typed tab registry (`SETTINGS_TABS`: `{id, label, visible, render}`) and `initialTabId`. `components/SettingsTabs.tsx` — page title, shadcn Tabs bar, `?tab=` kept in the URL with `history.replaceState`.
- Google Drive is not in Settings: it moved to the org's Knowledge Bases → Connectors tab (owner 2026-11-23).
- `contract.ts` — `SETTINGS_ROUTE`, `ORG_ROLE_PATHS`, `rolePath(scope, role)` and the provider-kind rules mirrored from core.
- `role-fit.ts` — `SETTINGS_ROLES` and `fitsRole(model, role)`, the mirror of core's `RequirementsForRole`.
- `role-view.ts`, `scope-roles.ts` — pure rules: which face a role row shows, and what a role resolves to per scope.
- `useRoleDraft.ts` — the unsaved edits of one tab and `planSave` (draft → PUT / DELETE requests, in role order).
- `useSettingsPage.ts` — tab state, the discard prompt, save and sync.
- `api.ts` — `saveRoles`, `testModel`, provider create / update / delete / sync / connection test, `updateCapabilities`.
- `provider-form.ts` — the provider form's fields, validation and request bodies.
- `model-form.ts`, `components/ManualModelDialog.tsx` — manual model input, validation and creation via the generated `ModelInput` contract.
- `components/SettingsModels.tsx` also hosts the **Budget guard** row on the platform tab (M4.1, `features/budget`): `getSettingsData` loads `budget` with the rest, `useBudgetDraft` holds the two caps, and one shared `SaveBar` saves whichever of the role draft and the caps changed (`saveChanged` in `SettingsModels.tsx`). `components/ScopeBudget.tsx` picks the row of the tab shown: the platform Budget guard, or on the org tab the **Org budget** row (`features/budget/OrgBudgetSection`, M6 6.2-5; `getSettingsData` loads `orgBudget` for the current org; `useOrgBudgetDraft` sits beside `useBudgetDraft` and `combineCaps` makes both one input to the Save bar and the tab prompt).
- The **Failed jobs** row (M4.2, `features/jobs/JobsLinkSection`) follows the Budget row on the platform tab and ends the org tab: the page starts the current org's dead-letter read alongside the core Settings reads, then supplies its promise to a Suspense slot in `features/jobs/server-sections.tsx`. `features/jobs/JobsLinkSkeleton.tsx` holds the row's place until that result arrives.
- `components/` — `SettingsModels` (page), `RoleList` and `RoleRow` (+ `RoleBody`, `RoleControls`, `RoleFacts`),
  `ModelCombobox` (Popover + Command), `ProvidersSection`, `ProviderTable`, `ProviderDialog`, `CapabilityDialog`.

## Dependencies

- Uses: core `GET/POST /providers`, `PATCH/DELETE /providers/{id}`, `POST /providers/{id}/sync`, `POST /providers/{id}/test`, `GET/POST /models`,
  `PATCH /models/{id}`, `POST /models/{id}/test`, `GET/PUT/DELETE /model-roles[/{role}]`,
  `GET/PUT/DELETE /orgs/{orgId}/model-roles[/{role}]`; `features/registry/types.ts`; `features/orgs/server.ts`
  (`getCurrentOrg`); the shared `components/ui/SaveBar`; `components/ui/Popover.tsx` and `Command.tsx` (`cmdk` 1.1.1).
- Used by: the workspace layout (nav entry "Cài đặt").

## Run & test

```bash
cd frontend
npm run test -- features/settings
npm run e2e -- e2e/settings.spec.ts --project=desktop   # needs `npm run dev:mock`
```

## Conventions

- The page edits one scope at a time; the draft belongs to the tab on screen and is dropped (after asking) when the tab changes.
- A successful save keeps the draft until the refreshed roles arrive, so rows never flash back to the old value.
- Core re-checks every role against the model's capabilities (`LLM_MODEL_CAPABILITY_MISMATCH`); `fitsRole` only orders the picker.
- The Test result ("Đã thử · N ms") lives in component state and disappears on reload (owner gate, answer 5).
- An org decision role with a fallback source names the fast chat model in that org, even when its fast chat role overrides the platform.
- Providers and models are platform-wide; only role assignments change with the scope.
- All eleven provider kinds are selectable. `provider-defaults.ts` supplies editable starting URLs; Azure requires a deployment URL. An address change without a new key drops the stored key in core, and the form explains this.
- A Test or Sync with `LLM_PROVIDER_SYNC_UNSUPPORTED` offers manual model addition; saving a new provider with this result opens the manual form directly. Manual creation is also available in every provider menu. Model IDs are required, display names default to the ID, and blank context/prices mean unknown; zero prices remain zero. Core role capabilities are offered here; embedding/rerank stay in ragx.
- Provider Test lists the upstream catalog using the saved provider configuration; save edits before testing from the provider menu. Decision models support OpenRouter only. Azure chat is deferred until deployment/API-version configuration is available.

A failed model Test shows its reason inline in the row. `RoleBody` stores the catalog code and request id; `RoleFacts` translates the code when it renders, so an existing failure follows a language switch.

## Common failures

- A failed Test keeps its inline alert visible until the next Test or model choice; other mutation errors use the shared toast.
- A model appears under "Không đủ năng lực" → its capabilities lack what the role needs, or are unknown (use "Sửa" if core allows it).
- Test answers "Provider từ chối key hoặc cấu hình" → the provider has no valid key; add one from the provider's menu.
- The org tab says there is no organization → core lists none; create one from that tab or the org switcher.

Assignable core roles are chat.default, chat.fast, vision and decision. Vision is retained for M5 chat image attachments when the chat model cannot read images.

- Models: the provider menu "Models" lists its stored models; Edit changes display name, capabilities, context window and prices (blank number = unknown; the model ID is read-only) via `PATCH /api/v1/models/{id}`; Delete confirms and shows `LLM_MODEL_IN_USE` (role assigned or Agent pins it) inline.

## Tabs (F2, owner 2026-12-06)

Tabs, in order: **Mô hình / Models** (platform admin only; everything the page held before, `keepAlive` so an unsaved draft survives a tab switch) and **Thành viên / Members** (platform admin, or `members.read` in the current org). The active tab is `?tab=models|members`; an unknown or hidden value falls back to the first visible tab; `?scope=org` implies the models tab. A new tab is one registry entry. When only one tab is visible the bar is not drawn: the section's own heading already names it, so a one-item bar would repeat it. Below md the bar scrolls sideways if needed and triggers are 44px high.

## Member view (RBAC C3)

A member never reaches the models tab, providers, roles, budget or Jobs: the page does not call `getSettingsData` or the dead-letter read for them, and they get the Members tab when they hold `members.read`, otherwise the 404 state.

## Members (RBAC C4)

`components/MembersSlot.tsx` is the Members tab body and mounts `features/members/MembersSection` (it was the end of the org tab before F2). Member changes save at once, so the section sits outside the models tab's Save bar draft. `page.tsx` passes the org id and, for a member, the signed-in email from `getMe()`.
