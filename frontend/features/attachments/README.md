# features/attachments

## Purpose

Files attached to a chat message (M5.2, spec §5, rulings R1–R10): the composer's upload queue and chip tray, the
chips of sent messages with their status, and Save to KB. Bytes go browser → ragx storage through a presigned POST
that core hands out under the conversation; the chat request only ever carries `attachment:<id>` file parts (R7). It
does not own the composer itself (`features/chat/components/Composer.tsx`) nor the evidence panel.

## Entry points

- `contract.ts` — `ATTACHMENT_PATHS` (core routes under `/conversations/{id}/attachments`), `ChatAttachment` types.
- `upload-rules.ts` — the limits of `contracts/chat-attachment.json` (20 per message, 100 per conversation, 100 MB,
  KB extensions, `attachment:` scheme), `validateAttachments(files, {message, conversation})` → `{accepted,
problems}`, `attachmentUrl`, `attachmentIdOf`. `upload-rules.test.ts` fails when they drift from the contract.
- `preview.ts` — `PreviewTarget` (a sent attachment or a local draft), `AttachmentPreviewContext` (opens the chat's
  evidence panel; `ChatSurface` provides it), `previewKind`, `isLocallyPreviewable`, `documentParts` (page/sheet labels +
  blocks), `blockIsCited` (finds a cited passage in the rendered file).
- `api.ts` — `attachmentImageUrl` (the `<img src>`, no request), `getAttachmentContent`, `presignAttachment`, `confirmAttachment`, `getAttachment`, `deleteAttachment`, `listAttachments` (one
  page of `maxPerConversation`), `saveAttachmentToKb` (202 `SavedToKb`).
- `useAttachmentQueue.ts` — the tray: presign → `postToStorage` (progress) → confirm → poll every 1.5 s until ready
  or failed (2 minutes, then `ATTACHMENT_TIMEOUT` with Retry), 3 uploads at a time. `take()` empties the tray into a
  send; `restore(snapshot, code)` gives a refused send's chips back (`ATTACHMENT_NOT_READY` → processing and polling
  again; `ATTACHMENT_VISION_UNAVAILABLE` → the image chips fail with that reason). Used by `ChatSurface`.
- `useConversationAttachments.ts` — the list read once with a stored conversation (amendment #5); `statusOf(id)` is
  the record, `expired` (missing from the list), `unknown` (list failed: never claim expired) or `loading`. Files sent
  from this tab are `remember`ed so they never read as expired.
- `useAttachmentProblems.ts` — one `notify.problem` toast per refused batch.
- `components/AttachmentChip.tsx` — the paper tag (`ChipBody`, `chipFrame`, `ChipProgress`), failure and ready texts.
- `components/AttachmentTray.tsx` — draft chips (`role=list`), Delete/Backspace removal, Retry, polite live region.
- `components/MessageAttachments.tsx` — sent chips above a user message; a ready chip is a menu trigger.
- `components/ImageThumb.tsx` — the chip's thumbnail (icon until loaded, icon again on error) and `useObjectUrl` (revoked on unmount).
- `components/AttachmentPreviewMeta.tsx` — size · type · pages under the panel's file name.
- `components/SaveToKbAction.tsx` — `useSaveToKb` and the menu item; success toast links the KB, a file the KB already
  holds (status other than `pending`) is an info toast.

## Dependencies

- Uses: `lib/storage` (`postToStorage`, storage failure texts), `lib/api/client`, `lib/notify`, generated
  `lib/core/types`, `features/chat/ChatOrgContext`.
- Used by: `features/chat` (`Composer`, `ChatSurface`, `UserMessage`, `transport` guard).

## Run & test

```bash
cd frontend
npx vitest run features/attachments features/chat
```

## Conventions

- Limits are never repeated as literals in UI text: messages take `{max}`, `{size}`, `{types}` from `upload-rules.ts`.
- Attachments belong to the conversation, not the Agent: changing the Agent of a new chat keeps the tray.
- Image chips show a thumbnail (draft: object URL; sent: `…/image`, never for an expired chip); the whole file is read in the
  evidence panel (`features/chat/evidence/AttachmentDocument.tsx`), reached from the chip menu's View or a draft's icon/name.
- Removing a chip before sending is silent; a failed delete is left to core's purge.

## Common failures

- A chip of a message sent in this tab shows "Đã hết hạn" → the id was not `remember`ed before `session.send`.
- Send stays disabled with no reason → a chip is `failed`; the caption under the field says so.
