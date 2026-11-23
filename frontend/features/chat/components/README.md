# features/chat/components

## Purpose

Presentation components of the parent feature; API and draft logic stay in the feature module.

## Entry points

- `AgentOrb.tsx`: `OrbTint`, `AgentOrb`, `orbFor`.
- `AgentPicker.tsx`: `canPickAgent`, `AgentPicker`.
- `Answer.tsx`: `Answer` (its optional `className` replaces the type scale; the narration step passes the muted small one).
- `NarrationNote.tsx`: `NarrationNote`, `NarrationEvidenceContext` (the model's interim talk between tool rounds as a step of the work trail, drawn by `Answer`; the turn's citations arrive by context).
- `CodeBlock.tsx`: `CodeBlock` (fenced block: language label, Copy, sideways scroll), `InlineCode`, `codeOfPre` (reads a Markdown `<pre>` tree). `Answer` maps `pre` to the block and `code` to the inline style; the light-paper evidence preview (`evidence/PreviewView.tsx`) keeps its own page-ink code styling.
- `ApprovalSign.tsx`: `ApprovalDecision`, `ApprovalSign`.
- `AssistantMessage.tsx`: `PendingReply`, `AssistantMessage`, `UserMessage` (file parts as `features/attachments` chips above the text).
- `Composer.tsx`: `Composer`, `ComposerAttachments` — the paperclip (hidden picker), page drop (`hooks/useWindowDrop`) and pasted files go to the attachment queue; the tray sits above the field; Send waits while chips upload or failed ones remain, with the reason as a visible caption tied by `aria-describedby`.
- `ChatHeader.tsx`: `ChatHeader`.
- `ChatHero.tsx`: `HERO_STAGGER_MS`, `heroStep`, `heroStyle`, `HeroIntro`, `HeroSources`.
- `CitationPassage.tsx`: `CitationPassage` (an attachment source without stored text says so instead of fetching a KB preview). Stored blocks, the snippet and the fetched preview are all drawn as Markdown through the shared `evidence/MarkdownBlock` (a table block is a real table, `**bold**` is bold) on the `page-hit` highlight, inside a box capped at `max-h-56` that scrolls vertically, while a wide table scrolls sideways in its own wrapper, so the 320px card and the touch sheet never overflow.
- Additional support and regression files are colocated.

## Dependencies

- Uses: `@/components/ListStates`, `@/components/Orb`, `@/components/lineIcons`, `@/components/lines`, `@/components/ui/Badge`, `@/components/ui/Button`, `@/components/ui/Command`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/chat/components
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
