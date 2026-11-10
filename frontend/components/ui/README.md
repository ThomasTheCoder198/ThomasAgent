# UI controls

## Purpose

Shared shadcn/Radix controls in the Editorial Trust skin. Standard behavior stays with the library; product composition belongs to feature modules.

## Entry points

Controls are imported by named file. `Checkbox` wraps Radix Checkbox with the existing input, focus and primary tokens; pair it with a labelled 44px target on phones.

## Dependencies

Radix UI, lucide-react, `lib/cn` and the existing global semantic tokens.

## Run & test

Run frontend unit tests, lint and typecheck. Tools dialog tests exercise the checkbox in its labelled form and browser E2E covers the upload flow.

## Form and destructive conventions (FB-18)

- **Required fields**: pass `required` to `Field`. It draws an `aria-hidden` asterisk in the label and gives the control `aria-required` (spread `control` onto it). Optional fields stay unmarked. There is no "* required" legend (owner 2026-11-10, FB-26): the red `*` after the label is the whole convention, it stays `aria-hidden`, and screen readers get `aria-required` on the control. Validation stays in our own code (`noValidate`), so keep the native `required` attribute only where a form already has it.
- **Placeholders**: an example value in the expected format, in the muted placeholder colour (`https://mcp.example.com/mcp`, `my-server`, `name@company.com`, `VD: Trợ lý hỗ trợ`). Never the label's words, never instructions (those go in `hint`), never the only label. vi and en keys are added together (vi examples are prefixed `VD:`; formats like URLs and emails stay literal).
- **Destructive buttons**: `Button variant="destructive"` uses `bg-destructive-solid` with `text-destructive-foreground` (white in both themes, >= 4.5:1; guarded by `lib/contrast.test.ts`). `--destructive` stays the lighter text/border red for inline errors; do not put white text on it. New destructive fills use `--destructive-solid`.
