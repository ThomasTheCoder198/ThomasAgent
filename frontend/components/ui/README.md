# UI controls

## Purpose

Shared shadcn/Radix controls in the Editorial Trust skin. Standard behavior stays with the library; product composition belongs to feature modules.

## Entry points

`modal-classes.ts` holds the backdrop and window classes Dialog, AlertDialog and Sheet share.

Controls are imported by named file. `Checkbox` wraps Radix Checkbox with the existing input, focus and primary tokens; pair it with a labelled 44px target on phones.

## Dependencies

Radix UI, lucide-react, `lib/cn` and the existing global semantic tokens.

## Run & test

Run frontend unit tests, lint and typecheck. Tools dialog tests exercise the checkbox in its labelled form and browser E2E covers the upload flow.

## Form and destructive conventions (FB-18)

- **Required fields**: pass `required` to `Field`. It draws an `aria-hidden` asterisk in the label and gives the control `aria-required` (spread `control` onto it). Optional fields stay unmarked. There is no "* required" legend (owner 2026-11-10, FB-26): the red `*` after the label is the whole convention, it stays `aria-hidden`, and screen readers get `aria-required` on the control. Validation stays in our own code (`noValidate`), so keep the native `required` attribute only where a form already has it.
- **Placeholders**: an example value in the expected format, in the muted placeholder colour (`https://mcp.example.com/mcp`, `my-server`, `name@company.com`, `VD: Trợ lý hỗ trợ`). Never the label's words, never instructions (those go in `hint`), never the only label. vi and en keys are added together (vi examples are prefixed `VD:`; formats like URLs and emails stay literal).
- **Destructive buttons**: `Button variant="destructive"` uses `bg-destructive-solid` with `text-destructive-foreground` (white in both themes, >= 4.5:1; guarded by `lib/contrast.test.ts`). `--destructive` stays the lighter text/border red for inline errors; do not put white text on it. New destructive fills use `--destructive-solid`.

## Borders (owner 2026-11-11)

No ink borders on shared components. `--border` is the soft `--divider` hairline for containers and floating layers (menus, popovers, select lists, the save bar). Fields (`Input`, `Textarea`, `SelectTrigger`, `SearchField` framed, the `outline` Button) use `--input`, a warm mid-brown, because a field edge must stay 3:1 against its surround. The segmented control is a `bg-muted` track with no border, and the sidebar rows and org plate are fills. Ink (`--outline`) is left to the primary Button's sticker and the chat composer.

## Search fields and links (owner 2026-11-11)

`SearchField` is the one search input: a flat row inside menus, `framed` (input stroke, field fill) on pages such as the Agents list and the Composio catalog. Its focus is quiet: the stroke and the glass turn to ink, with no violet ring or halo. Links and the `link` Button are never underlined (owner 2026-11-12), not at rest and not on hover: a link is `text-link font-medium`, and hover turns its colour to `foreground`.

## Tooltip (RBAC C4)

`Tooltip.tsx` wraps Radix Tooltip (`TooltipProvider`, `Tooltip`, `TooltipTrigger`, `TooltipContent`) on the floating-layer skin (popover surface, hairline, soft lift). Put the trigger on a focusable control: a natively `disabled` control gets no focus or pointer events, so a locked control that needs a reason uses `aria-disabled` instead (see `features/members/PermissionMatrix.tsx`).
