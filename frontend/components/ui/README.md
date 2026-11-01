# UI controls

## Purpose

Shared shadcn/Radix controls in the Editorial Trust skin. Standard behavior stays with the library; product composition belongs to feature modules.

## Entry points

Controls are imported by named file. `Checkbox` wraps Radix Checkbox with the existing input, focus and primary tokens; pair it with a labelled 44px target on phones.

## Dependencies

Radix UI, lucide-react, `lib/cn` and the existing global semantic tokens.

## Run & test

Run frontend unit tests, lint and typecheck. Tools dialog tests exercise the checkbox in its labelled form and browser E2E covers the upload flow.
