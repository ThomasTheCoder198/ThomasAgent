# components

## Purpose

Presentational building blocks with no data fetching. `ui/` holds the shadcn/ui controls (Radix underneath)
restyled to the Editorial Trust system in `ifixai.ai-design.md`;
the top level holds the brand wordmark, the tool-source components and the shared compositions (lists, the delete
confirmation) that feature code composes.

## Entry points

`lines.ts` also maps the core wire name `composio` to the established `cmp` token and supplies orb colour variables/fallbacks.

- `lines.ts` — the single map from a line (`kb | mcp | cmp | app | model`) to its classes; use it instead of writing colours.
- `LoadingStatus.tsx` — the announced wrapper around a route's loading skeletons (server component).
- `chart/` — the pieces of the hand-drawn SVG bar charts (Usage and the chat chart widget): `geometry.ts` (scale, ticks, label spacing, bar outline), `primitives.tsx` (grid and tooltip surface), `useActiveBar.ts` (which tooltip is open, by mouse, touch or Escape).
- `ConfirmDelete.tsx` — the shared confirmation for a destructive action: an AlertDialog that names the item, runs the injected `onConfirm`, toasts the outcome and stays open on failure. `confirmLabel` / `cancelLabel` replace `common.delete` / `common.cancel`.
- `lineIcons.ts` — one glyph per tool line (KB library, MCP plug, Composio workflow, Apps window), shared by the run line, approval signs and Agent settings.
- `BrandMark.tsx` — the wordmark: a 16px violet square and "ThomasAgent" in Newsreader (`labelClassName` lets the rail hide the text). `LineBadge.tsx` — a tool source's name pill in its line colour (`lineBg` + `onLine`, a contrast-checked pair). `LineDots.tsx` — small dots for the sources a conversation or nav item touches.
- `ui/Button.tsx` — `Button` (`variant`: `default | outline | secondary | ghost | destructive | link`; `size`: `sm | default | lg | hero | icon | icon-sm`; `asChild`; `pending`). Only `default` wears the sticker (ink outline + hard offset shadow, lifts on hover, sinks on press). Hover/press are Motion springs (`motion.button`; `asChild` keeps a CSS equivalent); the file is `"use client"`, so server components may render it but must not call `buttonVariants`. `pending` sets `aria-busy`, disables the button and puts a `Loader2` spinner before the label (it replaces the glyph on icon sizes). Every size is at least 44px tall below md. An icon-only button needs `aria-label` (and `title`).
- `ui/Popover.tsx`, `ui/Command.tsx` — the shadcn Combobox pieces (Radix Popover + `cmdk` 1.1.1, owner 2026-10-18), hand-adapted to PascalCase and the ifixai.ai-design.md tokens (lift shadow, `rounded-md` rows); used by the Settings model picker.
- `ui/Input.tsx`, `ui/Textarea.tsx`, `ui/Label.tsx`, `ui/Select.tsx` — fields on a card fill with the input stroke, 4px radius, 40px (44px below md).
- `ui/Field.tsx` — `Field` (label above, render-prop control, hint / error / mono footer below; wires `id`, `aria-describedby`, `aria-invalid`) and `SwitchField` (labelled on/off row with a hint).
- `ui/OsWindow.tsx` — shared window frame, titlebar and padded body for modal layers and sign-in. `ui/Dialog.tsx`, `ui/AlertDialog.tsx`, `ui/Sheet.tsx` — Radix modal layers with OS window chrome. Their original title nodes remain the accessible names, visually positioned in the titlebar. Pass `returnFocusRef` when the opener may unmount (a menu item); `useModalLayer` remembers the opener and falls back to `<main>`, and ignores presses on a toast. `DialogHeading` gives optional descriptions an sr-only fallback. `AlertDialog` is for confirmations that must be answered.
- `ui/DropdownMenu.tsx`, `ui/Tabs.tsx` (underline style; the 2px bar slides between triggers via Motion `layoutId`), `ui/Switch.tsx`, `ui/ToggleGroup.tsx`, `ui/Badge.tsx`, `ui/Skeleton.tsx` — shadcn components over `radix-ui` 1.6.7. Never build these controls by hand: Radix owns focus trapping, roving focus, Escape and the semantics.
- `MotionProvider.tsx` — `MotionConfig` (`reducedMotion="never"`, a snappy spring) mounted in `app/layout.tsx`, and `useGentleMotion()` (`reduced`, `orbSpeed`). `Orb.tsx` — the Thinking Orb drawn with the library's engine (`thinking-orbs/engine`) because `<ThinkingOrb>` freezes under reduced motion; ours keeps running at 0.6x. `ui/focus.ts` — shared focus looks: `pressFocus` (keyboard-only 3px ring for buttons, tabs, toggles) and `fieldFocus` (violet border + soft halo, no ring offset).
- `ui/SegmentedChoice.tsx` — one-of-N choice on `ToggleGroup` (single) with a card-coloured pill that slides to the selection; a press on the chosen segment does not clear it.
- `ui/SettingsSection.tsx` — one settings row (title + hint left, control right from `lg`), divided by hairlines.
- `ui/Table.tsx` — shadcn table primitives with 12px row padding; `SettingsSection` accepts an optional `id` for anchored settings rows.
- `ui/InlineAlert.tsx` — in-place error: destructive text and icon, no box.
- `ui/SaveBar.tsx` — the shared floating Save bar (fixed to the shell content column, in-flow spacer while dirty, `errorMessage` instead of draft errors); used by Agent settings (profile and Tools tab), Widget and Settings.
- `ui/Sonner.tsx` — `Toaster` (mounted once in `app/layout.tsx`): bottom right on desktop, raised above a visible shared SaveBar; top centre below md. It keeps the compact OS window border and shadow, at most `MAX_VISIBLE_TOASTS`, and a close button. Raise toasts through `lib/notify.ts` / `lib/useNotify.ts`, never `toast()` directly. Sonner's live region is polite, so error notices wrap their text in a `role="alert"` node.
- `ui/useModalLayer.ts` — focus return and toast-aware outside-press handling shared by Dialog, AlertDialog and Sheet.

## Dependencies

- Uses: `lib/cn`, `lib/notify`, lucide-react, `class-variance-authority`, `sonner`, `tw-animate-css` (enter/exit utilities such as `animate-in`), next-themes, next-intl (close labels).
- Used by: every feature. `components.json` configures the shadcn CLI (aliases, `@/lib/cn` as the utils module). The CLI writes kebab-case files, which collide with PascalCase on NTFS: generate into a scratch directory and copy deliberately.

## Run & test

```bash
cd frontend
npx vitest run components lib
```

## Conventions

New controls take an accessible name. Colours come from tokens in `app/globals.css` (shadcn names: `bg-background`, `text-muted-foreground`, `border-border`, ...). Shadows: `shadow-sticker` only on the primary button and the composer; `shadow-lift` on floating layers. Tailwind inlines shadow values, so dark-theme shadows are driven by `--lift-ink`, not by redefining `--shadow-lift`. Motion uses the shared keyframes there (`animate-rise | fade | pop | stem | hit`, plus `caret`), `tw-animate-css` for overlays, and the `ease-out-expo` curve. Entrances stagger with `lib/stagger.ts` (CSS, first 10 rows). Reduced motion is gentle, not off: transitions, hover/press, fades and orbs keep running; `--rise-y` drops to 0 (fade only), decorative keyframes run shorter, and a sheet fades in place instead of sliding.

## Lists (FB-5b)

- `Pager.tsx` — Prev/Next with `aria-live` page label; hidden for a single page; `pagerKeyHandler` for arrow keys.
- `ListStates.tsx` — skeleton rows, inline retry row with the request id, the sentinel; pairs with `hooks/useCursorList`.
- `ui/Sheet.tsx` — `chrome="none"` for frameless edge drawers.
