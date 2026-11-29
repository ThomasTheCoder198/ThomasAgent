# features/chat/evidence

## Purpose

Chat citation/evidence views, document previews and run inspection.

## Entry points

- `EvidencePanel.tsx`: `EvidenceTab`, `EvidencePanel` (`attachmentStatus` marks an expired attachment).
- `AttachmentDocument.tsx`: the whole attachment on light paper (picture, txt `<pre>`, or core's extracted Markdown with page/sheet labels), with truncated / no-text / expired / error+Retry states and optional passage highlighting.
- `AttachmentEvidence.tsx`: `AttachmentEvidence`, `citedPassages`, `useAttachmentPlace` — an attachment citation shows the whole document with the cited block highlighted; the passage-only view stays above it when nothing matches, or alone when the file expired. `EvidencePanel` also takes `target` (a chip's View) and `conversationId`.
- `preview.ts`: `loadPreview`, `clearPreviewCache`.
- `MarkdownBlock.tsx`: `MarkdownBlock`, the one page-ink Markdown map shared by `PreviewView` and the citation popover (`components/CitationPassage.tsx`).
- `PreviewView.tsx`: `PreviewView`. Parsers hand blocks over as Markdown, so every block except `code` / `formula` (kept in a `<pre>`) renders through `MarkdownBlock` (`react-markdown` + `remark-gfm`): a pipe table becomes a real table inside an `overflow-x-auto` wrapper (a wide table scrolls sideways, never wraps its pipes), `**bold**` is bold, long words and URLs break. Colours come from the paper's `page-ink`, never UI tokens, because the page stays light paper in both themes. Spacing follows the panel's own width, not the viewport: the Evidence tab content is a Tailwind `@container`, and the paper (`PreviewView`), its wrapper and the skeleton use `@lg:` (512px of panel) to go from `px-4` / `p-3` to `px-6` / `p-4`. The docked column (384px) and the md-lg right sheet are always narrow, so the paper takes the full width there with no left gutter.
- `RunInspector.tsx`: `RunInspector`.
- `SourceList.tsx`: `SourceList`.
- `useFilePreview.ts`: `PreviewState`, `useFilePreview`.

## Dependencies

- Uses: `@/components/ui/Button`, `@/components/ui/InlineAlert`, `@/components/ui/Sheet`, `@/components/ui/Skeleton`, `@/components/ui/Tabs`, `@/features/inspector/InspectorSkeleton`, `@/features/inspector/InspectorWaterfall`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/chat/evidence
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
