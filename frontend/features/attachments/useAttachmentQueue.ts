"use client";

import type { FileUIPart } from "ai";
import { useLocale } from "next-intl";
import { useCallback, useEffect, useRef, useState, type RefObject } from "react";

import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode, errorDefinitions } from "@/lib/errors/codes.gen";
import { StorageUploadError, postToStorage } from "@/lib/storage/post";

import { confirmAttachment, deleteAttachment, getAttachment, presignAttachment } from "./api";
import type { ChatAttachment } from "./contract";
import { attachmentUrl, validateAttachments, type AttachmentProblem } from "./upload-rules";

/** How often a chip asks whether ragx has finished reading its file, and when it gives up. */
export const ATTACHMENT_POLL_MS = 1500;
export const ATTACHMENT_POLL_MAX_MS = 120_000;
/** Uploads that run at once; the rest wait their turn ("queued"). */
export const ATTACHMENT_PARALLEL_UPLOADS = 3;

const HTTP_SERVER_ERROR = 500;
const SPARE_MEDIA_TYPE = "application/octet-stream";

/**
 * Why a chip failed. `code` is a catalog code (or a client reason); `storage` is set for a failed POST to storage,
 * which has its own texts; `scope` is the limit a `ATTACHMENT_LIMIT_REACHED` refusal names.
 */
export type AttachmentFailure = {
  code: string;
  retryable: boolean;
  storage?: StorageUploadError;
  scope?: string;
  requestId?: string;
};
/** Client-side failure code: ragx did not finish reading the file in time. */
export const TIMEOUT_CODE = "ATTACHMENT_TIMEOUT";

export type AttachmentState = "queued" | "uploading" | "processing" | "ready" | "failed";
export type AttachmentItem = {
  /** Local key, stable across retries (a retry may get a new attachment id). */
  key: string;
  file: File;
  state: AttachmentState;
  /** Bytes sent to storage so far. */
  loaded: number;
  attachment?: ChatAttachment;
  failure?: AttachmentFailure;
};

/** A state change worth announcing in the tray's polite live region. */
export type AttachmentEvent = { key: string; name: string; kind: "ready" | "failed"; seq: number };

type Target = { orgId: string; conversationId: string };

type Options = Target & {
  /** Attachments the conversation already stores (from the list loaded with it). */
  storedCount: number;
  /** Files refused before upload: the reasons, and how many files were left out. */
  onProblems: (problems: AttachmentProblem[], refused: number) => void;
  onError: (error: unknown) => void;
};

const isAbort = (error: unknown) => error instanceof Error && error.name === "AbortError";

class ReadTimeout extends Error {
  constructor() {
    super(TIMEOUT_CODE);
    this.name = "ReadTimeout";
  }
}

export function failureOf(error: unknown): AttachmentFailure {
  if (error instanceof ReadTimeout) return { code: TIMEOUT_CODE, retryable: true };
  if (error instanceof StorageUploadError) return { code: error.code, retryable: true, storage: error };
  if (error instanceof ApiError) {
    const spec = errorDefinitions[error.code as ErrorCode];
    const scope = typeof error.details?.scope === "string" ? error.details.scope : undefined;
    return {
      code: error.code,
      retryable: (spec?.retryable ?? false) || error.status >= HTTP_SERVER_ERROR,
      scope,
      requestId: error.requestId,
    };
  }
  return { code: ErrorCode.CLIENT_NETWORK_ERROR, retryable: true };
}

/** A failed status read off ragx's record: its code is the extraction outcome (INGEST_NO_TEXT, PROVIDER_UNAVAILABLE…). */
function recordFailure(attachment: ChatAttachment): AttachmentFailure {
  const code = attachment.errorCode ?? ErrorCode.ATTACHMENT_FAILED;
  return { code, retryable: errorDefinitions[code as ErrorCode]?.retryable ?? false };
}

const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve, reject) => {
    const timer = setTimeout(resolve, ms);
    signal.addEventListener(
      "abort",
      () => {
        clearTimeout(timer);
        reject(new DOMException("cancelled", "AbortError"));
      },
      { once: true },
    );
  });

const isWorking = (attachment: ChatAttachment) =>
  attachment.status === "processing" || attachment.status === "uploading";

/** Polls until ragx leaves `processing`, at most `ATTACHMENT_POLL_MAX_MS`. */
async function pollUntilRead(
  target: () => Target,
  attachment: ChatAttachment,
  locale: Locale,
  signal: AbortSignal,
  onUpdate: (attachment: ChatAttachment) => void,
): Promise<ChatAttachment> {
  const deadline = Date.now() + ATTACHMENT_POLL_MAX_MS;
  let current = attachment;
  while (isWorking(current)) {
    if (Date.now() >= deadline) throw new ReadTimeout();
    await sleep(ATTACHMENT_POLL_MS, signal);
    current = await getAttachment(target(), current.id, locale, signal);
    onUpdate(current);
  }
  return current;
}

/** The tray's files for `sendMessage`: `attachment:` URLs only, never the bytes (R7, 1 MiB chat body). */
export function readyParts(items: readonly AttachmentItem[]): FileUIPart[] {
  return items.flatMap((item) =>
    item.state === "ready" && item.attachment
      ? [
          {
            type: "file" as const,
            mediaType: item.attachment.mediaType || item.file.type || SPARE_MEDIA_TYPE,
            filename: item.attachment.name,
            url: attachmentUrl(item.attachment.id),
          },
        ]
      : [],
  );
}

/**
 * A refused send's chips. `ATTACHMENT_NOT_READY`: back to processing (polling resumes). `ATTACHMENT_VISION_UNAVAILABLE`:
 * the image chips fail with that reason; the others stay ready.
 */
function restoredItems(snapshot: readonly AttachmentItem[], code: string | undefined): AttachmentItem[] {
  return snapshot.map((item): AttachmentItem => {
    if (code === ErrorCode.ATTACHMENT_NOT_READY && item.attachment)
      return { ...item, state: "processing", attachment: { ...item.attachment, status: "processing" } };
    if (code === ErrorCode.ATTACHMENT_VISION_UNAVAILABLE && item.attachment?.mode === "image")
      return { ...item, state: "failed", failure: { code, retryable: false } };
    return item;
  });
}

/**
 * A storage or presign failure, and a record ragx itself marked failed, start over (a terminal record never leaves
 * `failed`, so polling it would fail the chip again at once). Only a failed status read or a timeout, where the
 * record was last seen working, resumes polling.
 */
function retryChange(item: AttachmentItem): Partial<AttachmentItem> {
  const { attachment } = item;
  if (attachment && isWorking(attachment) && attachment.status !== "uploading" && !item.failure?.storage)
    return { state: "processing", attachment: { ...attachment, status: "processing" }, failure: undefined };
  return { state: "queued", attachment: undefined, failure: undefined };
}

/** A terminal record is replaced by a new upload, so the old one is deleted; its chip keeps its place (same key). */
const isTerminalRecord = (item: AttachmentItem) => item.attachment?.status === "failed";

let keySeq = 0;
const newKey = () => `att-${Date.now()}-${(keySeq += 1)}`;

/** The items, mirrored in a ref so async steps read the latest; `patch` changes one by key. */
function useItemStore() {
  const [items, setItemsState] = useState<AttachmentItem[]>([]);
  const [event, setEvent] = useState<AttachmentEvent | undefined>(undefined);
  const itemsRef = useRef<AttachmentItem[]>([]);
  const setItems = useCallback((change: (current: AttachmentItem[]) => AttachmentItem[]) => {
    itemsRef.current = change(itemsRef.current);
    setItemsState(itemsRef.current);
  }, []);
  const patch = useCallback(
    (key: string, change: Partial<AttachmentItem>) =>
      setItems((current) => current.map((item) => (item.key === key ? { ...item, ...change } : item))),
    [setItems],
  );
  const find = useCallback((key: string) => itemsRef.current.find((i) => i.key === key), []);
  const announce = useCallback((key: string, kind: AttachmentEvent["kind"]) => {
    const name = itemsRef.current.find((i) => i.key === key)?.file.name;
    if (name) setEvent((previous) => ({ key, name, kind, seq: (previous?.seq ?? 0) + 1 }));
  }, []);
  return { items, itemsRef, event, setItems, patch, find, announce };
}

type Store = ReturnType<typeof useItemStore>;

/** One chip's pipeline: presign → storage (progress) → confirm → poll; a restored or retried chip only polls. */
function useRunner(store: Store, targetRef: RefObject<Target>, locale: Locale) {
  const controllers = useRef(new Map<string, AbortController>());
  const { patch, find, announce } = store;
  const runItem = useCallback(
    async (key: string) => {
      const item = find(key);
      if (!item) return;
      const controller = new AbortController();
      controllers.current.set(key, controller);
      const { signal } = controller;
      const target = () => targetRef.current;
      try {
        let attachment = item.attachment;
        if (!attachment || attachment.status === "uploading") {
          patch(key, { state: "uploading", loaded: 0, failure: undefined });
          const ticket = await presignAttachment(target(), item.file, locale, signal);
          patch(key, { attachment: ticket.attachment });
          await postToStorage(ticket, item.file, (loaded) => patch(key, { loaded }), signal);
          attachment = await confirmAttachment(target(), ticket.attachment.id, locale, signal);
        }
        patch(key, { state: "processing", attachment, failure: undefined });
        const read = await pollUntilRead(target, attachment, locale, signal, (a) =>
          patch(key, { attachment: a }),
        );
        const ready = read.status === "ready";
        patch(key, {
          state: ready ? "ready" : "failed",
          attachment: read,
          failure: ready ? undefined : recordFailure(read),
        });
        announce(key, ready ? "ready" : "failed");
      } catch (error) {
        if (isAbort(error)) return;
        patch(key, { state: "failed", failure: failureOf(error) });
        announce(key, "failed");
      } finally {
        controllers.current.delete(key);
      }
    },
    [announce, find, locale, patch, targetRef],
  );
  useEffect(() => {
    const live = controllers.current;
    return () => {
      for (const controller of live.values()) controller.abort();
    };
  }, []);
  const cancel = useCallback((key: string) => controllers.current.get(key)?.abort(), []);
  return { runItem, cancel };
}

/** Starts queued items while fewer than the parallel cap are uploading. */
function useScheduler(store: Store, runItem: (key: string) => Promise<void>) {
  const { items, itemsRef, patch } = store;
  useEffect(() => {
    const free = ATTACHMENT_PARALLEL_UPLOADS - items.filter((i) => i.state === "uploading").length;
    if (free <= 0) return;
    for (const item of items.filter((i) => i.state === "queued").slice(0, free)) {
      // The ref, not this render's `items`: a re-run of the effect (Strict Mode) must not start an item twice.
      if (itemsRef.current.find((i) => i.key === item.key)?.state !== "queued") continue;
      patch(item.key, { state: "uploading" });
      void runItem(item.key);
    }
  }, [items, itemsRef, patch, runItem]);
}

function blockingOf(items: readonly AttachmentItem[]) {
  const uploading = items.filter((i) => i.state !== "ready" && i.state !== "failed").length;
  const failed = items.filter((i) => i.state === "failed").length;
  return uploading > 0 || failed > 0 ? { uploading, failed } : undefined;
}

/** Adding (after the client check) and removing chips; removal cancels the upload and deletes the attachment. */
function useAddRemove(
  store: Store,
  runner: ReturnType<typeof useRunner>,
  context: { targetRef: RefObject<Target>; locale: Locale } & Pick<
    Options,
    "storedCount" | "onProblems" | "onError"
  >,
) {
  const { itemsRef, setItems, find } = store;
  const { targetRef, locale, storedCount, onProblems, onError } = context;
  function add(files: readonly File[]) {
    const count = itemsRef.current.length;
    const { accepted, problems } = validateAttachments(files, {
      message: count,
      conversation: storedCount + count,
    });
    if (problems.length > 0) onProblems(problems, files.length - accepted.length);
    const added = accepted.map((file): AttachmentItem => ({
      key: newKey(),
      file,
      state: "queued",
      loaded: 0,
    }));
    if (added.length > 0) setItems((current) => [...current, ...added]);
  }
  function remove(key: string) {
    const id = find(key)?.attachment?.id;
    runner.cancel(key);
    setItems((current) => current.filter((i) => i.key !== key));
    // Removing before sending is silent; core's purge removes an attachment whose delete failed.
    if (id) deleteAttachment(targetRef.current, id, locale).catch(onError);
  }
  return { add, remove };
}

/** Retry, and the send hand-off: `take` empties the tray into a send, `restore` gives a refused send's chips back. */
function useRetryTakeRestore(
  store: Store,
  runItem: (key: string) => Promise<void>,
  context: { targetRef: RefObject<Target>; locale: Locale } & Pick<Options, "onError">,
) {
  const { itemsRef, setItems, patch, find } = store;
  const { targetRef, locale, onError } = context;
  function retry(key: string) {
    const item = find(key);
    if (item?.state !== "failed") return;
    if (item.attachment && isTerminalRecord(item))
      deleteAttachment(targetRef.current, item.attachment.id, locale).catch(onError);
    const change = retryChange(item);
    patch(key, change);
    if (change.state === "processing") void runItem(key);
  }
  function take(): { parts: FileUIPart[]; snapshot: AttachmentItem[] } {
    const snapshot = itemsRef.current;
    setItems(() => []);
    return { parts: readyParts(snapshot), snapshot };
  }
  function restore(snapshot: readonly AttachmentItem[], code: string | undefined) {
    const restored = restoredItems(snapshot, code);
    if (restored.length === 0) return;
    setItems((current) => [...restored, ...current]);
    for (const item of restored) if (item.state === "processing") void runItem(item.key);
  }
  return { retry, take, restore };
}

/**
 * The composer's attachment tray: each file is presigned by core, posted straight to storage with progress,
 * confirmed, then polled until ragx has read it. Attachments belong to the conversation, not the Agent, so the queue
 * survives an Agent change. `take()` empties the tray into a send; `restore()` puts a refused send's chips back.
 */
export function useAttachmentQueue({ orgId, conversationId, storedCount, onProblems, onError }: Options) {
  const locale = useLocale() as Locale;
  const targetRef = useRef<Target>({ orgId, conversationId });
  useEffect(() => {
    targetRef.current = { orgId, conversationId };
  });
  const store = useItemStore();
  const runner = useRunner(store, targetRef, locale);
  useScheduler(store, runner.runItem);
  const { add, remove } = useAddRemove(store, runner, {
    targetRef,
    locale,
    storedCount,
    onProblems,
    onError,
  });
  const { retry, take, restore } = useRetryTakeRestore(store, runner.runItem, {
    targetRef,
    locale,
    onError,
  });
  return {
    items: store.items,
    event: store.event,
    add,
    remove,
    retry,
    readyParts: () => readyParts(store.itemsRef.current),
    take,
    restore,
    /** Why Send waits: files still on their way, or failed chips left in the tray. */
    blocking: blockingOf(store.items),
  };
}

export type AttachmentQueue = ReturnType<typeof useAttachmentQueue>;
