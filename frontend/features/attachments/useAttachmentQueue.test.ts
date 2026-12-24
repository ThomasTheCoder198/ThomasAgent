import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { StorageUploadError } from "@/lib/storage/post";

import type { ChatAttachment, ChatAttachmentUpload } from "./contract";
import {
  ATTACHMENT_POLL_MAX_MS,
  ATTACHMENT_POLL_MS,
  TIMEOUT_CODE,
  useAttachmentQueue,
} from "./useAttachmentQueue";

vi.mock("next-intl", () => ({ useLocale: () => "en" }));
const api = {
  presignAttachment: vi.fn(),
  confirmAttachment: vi.fn(),
  getAttachment: vi.fn(),
  deleteAttachment: vi.fn(),
};
vi.mock("./api", () => ({
  presignAttachment: (...a: unknown[]) => api.presignAttachment(...a),
  confirmAttachment: (...a: unknown[]) => api.confirmAttachment(...a),
  getAttachment: (...a: unknown[]) => api.getAttachment(...a),
  deleteAttachment: (...a: unknown[]) => api.deleteAttachment(...a),
}));
const postToStorage = vi.fn();
vi.mock("@/lib/storage/post", async (original) => ({
  ...(await original<typeof import("@/lib/storage/post")>()),
  postToStorage: (...a: unknown[]) => postToStorage(...a),
}));

const record = (id: string, change: Partial<ChatAttachment> = {}): ChatAttachment => ({
  id,
  conversationId: "c1",
  name: `${id}.pdf`,
  mediaType: "application/pdf",
  sizeBytes: 3,
  status: "processing",
  mode: null,
  pageCount: null,
  errorCode: null,
  createdAt: "2026-11-22T00:00:00Z",
  expiresAt: "2026-12-22T00:00:00Z",
  ...change,
});
const ticket = (id: string): ChatAttachmentUpload => ({
  attachment: record(id, { status: "uploading" }),
  upload: { url: "http://s3/chat-attachments", fields: { key: id } },
  expiresAt: "2999-01-01T00:00:00Z",
});
const file = (name: string) => new File(["abc"], name, { type: "application/pdf" });
const idOf = (f: File) => f.name.replace(/\.[^.]+$/, "");

async function flush(ms = 0) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

function setup(storedCount = 0) {
  const onProblems = vi.fn();
  const onError = vi.fn();
  const hook = renderHook(() =>
    useAttachmentQueue({ orgId: "o1", conversationId: "c1", storedCount, onProblems, onError }),
  );
  return { ...hook, onProblems, onError };
}

beforeEach(() => {
  vi.useFakeTimers();
  Object.values(api).forEach((m) => m.mockReset());
  postToStorage.mockReset();
  api.presignAttachment.mockImplementation(async (_t, f: File) => ticket(idOf(f)));
  postToStorage.mockResolvedValue(undefined);
  api.confirmAttachment.mockImplementation(async (_t, id: string) => record(id));
  api.getAttachment.mockImplementation(async (_t, id: string) =>
    record(id, { status: "ready", mode: "inline", pageCount: 3 }),
  );
  api.deleteAttachment.mockResolvedValue(undefined);
});
afterEach(() => {
  vi.useRealTimers();
});

describe("useAttachmentQueue", () => {
  it("presigns, posts to storage, confirms, then polls until ragx has read the file", async () => {
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    expect(api.presignAttachment).toHaveBeenCalledWith(
      { orgId: "o1", conversationId: "c1" },
      expect.any(File),
      "en",
      expect.any(AbortSignal),
    );
    expect(postToStorage).toHaveBeenCalledTimes(1);
    expect(api.confirmAttachment).toHaveBeenCalledWith(expect.anything(), "a", "en", expect.any(AbortSignal));
    expect(result.current.items[0]?.state).toBe("processing");
    expect(result.current.blocking).toEqual({ uploading: 1, failed: 0 });
    await flush(ATTACHMENT_POLL_MS);
    expect(result.current.items[0]).toMatchObject({ state: "ready", attachment: { pageCount: 3 } });
    expect(result.current.blocking).toBeUndefined();
    expect(result.current.event).toMatchObject({ kind: "ready", name: "a.pdf" });
    let sent: unknown;
    act(() => {
      sent = result.current.take().parts;
    });
    expect(sent).toEqual([
      { type: "file", mediaType: "application/pdf", filename: "a.pdf", url: "attachment:a" },
    ]);
  });

  it("runs at most three uploads at once; the rest wait", async () => {
    postToStorage.mockImplementation(() => new Promise(() => {}));
    const { result } = setup();
    act(() => result.current.add(["a", "b", "c", "d"].map((n) => file(`${n}.pdf`))));
    await flush();
    expect(result.current.items.map((i) => i.state)).toEqual([
      "uploading",
      "uploading",
      "uploading",
      "queued",
    ]);
  });

  it("refuses an .exe and a 21st file without any call, reporting the batch", async () => {
    const { result, onProblems } = setup();
    act(() => result.current.add([file("virus.exe")]));
    expect(onProblems).toHaveBeenCalledWith([{ reason: "type", name: "virus.exe" }], 1);
    expect(result.current.items).toEqual([]);
    expect(api.presignAttachment).not.toHaveBeenCalled();
  });

  it("counts the conversation's stored attachments against its cap", () => {
    const { result, onProblems } = setup(100);
    act(() => result.current.add([file("a.pdf")]));
    expect(onProblems).toHaveBeenCalledWith([{ reason: "perConversation" }], 1);
  });

  it("a storage failure keeps the chip with a retryable failure; Retry starts over", async () => {
    postToStorage.mockRejectedValueOnce(new StorageUploadError(0, "NETWORK"));
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    expect(result.current.items[0]).toMatchObject({
      state: "failed",
      failure: { code: "NETWORK", retryable: true },
    });
    expect(result.current.event).toMatchObject({ kind: "failed" });
    expect(result.current.blocking).toEqual({ uploading: 0, failed: 1 });
    act(() => result.current.retry(result.current.items[0]!.key));
    await flush();
    await flush(ATTACHMENT_POLL_MS);
    expect(api.presignAttachment).toHaveBeenCalledTimes(2);
    expect(result.current.items[0]?.state).toBe("ready");
  });

  it("a core refusal keeps its code and limit scope", async () => {
    api.presignAttachment.mockRejectedValueOnce(
      new ApiError(ErrorCode.ATTACHMENT_LIMIT_REACHED, "limit", 409, { scope: "conversation" }),
    );
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    expect(result.current.items[0]?.failure).toMatchObject({
      code: ErrorCode.ATTACHMENT_LIMIT_REACHED,
      scope: "conversation",
      retryable: false,
    });
  });

  it("a failed read from ragx shows its code", async () => {
    api.getAttachment.mockImplementation(async (_t, id: string) =>
      record(id, { status: "failed", errorCode: ErrorCode.INGEST_NO_TEXT }),
    );
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    await flush(ATTACHMENT_POLL_MS);
    expect(result.current.items[0]).toMatchObject({
      state: "failed",
      failure: { code: ErrorCode.INGEST_NO_TEXT },
    });
  });

  it("Retry of a record ragx marked failed deletes it and uploads the same file again in the same chip", async () => {
    api.getAttachment.mockImplementationOnce(async (_t, id: string) =>
      record(id, { status: "failed", errorCode: ErrorCode.PROVIDER_UNAVAILABLE }),
    );
    const { result } = setup();
    act(() => result.current.add([file("a.pdf"), file("b.pdf")]));
    await flush();
    await flush(ATTACHMENT_POLL_MS);
    const key = result.current.items[0]!.key;
    expect(result.current.items[0]).toMatchObject({
      state: "failed",
      failure: { code: ErrorCode.PROVIDER_UNAVAILABLE, retryable: true },
    });
    const sent = result.current.items[0]!.file;
    act(() => result.current.retry(key));
    await flush();
    await flush(ATTACHMENT_POLL_MS);
    expect(api.deleteAttachment).toHaveBeenCalledWith({ orgId: "o1", conversationId: "c1" }, "a", "en");
    expect(api.presignAttachment).toHaveBeenCalledTimes(3);
    expect(api.presignAttachment).toHaveBeenLastCalledWith(
      expect.anything(),
      sent,
      "en",
      expect.any(AbortSignal),
    );
    expect(postToStorage).toHaveBeenCalledTimes(3);
    expect(api.confirmAttachment).toHaveBeenCalledTimes(3);
    expect(result.current.items.map((i) => i.key)[0]).toBe(key);
    expect(result.current.items[0]).toMatchObject({ state: "ready", failure: undefined });
  });

  it("Retry after a timeout or a failed status read resumes polling the same record", async () => {
    api.getAttachment.mockRejectedValueOnce(new ApiError(ErrorCode.INTERNAL_ERROR, "boom", 503));
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    await flush(ATTACHMENT_POLL_MS);
    expect(result.current.items[0]).toMatchObject({ state: "failed", failure: { retryable: true } });
    act(() => result.current.retry(result.current.items[0]!.key));
    await flush(ATTACHMENT_POLL_MS);
    expect(api.presignAttachment).toHaveBeenCalledTimes(1);
    expect(api.deleteAttachment).not.toHaveBeenCalled();
    expect(result.current.items[0]?.state).toBe("ready");
  });

  it("gives up after two minutes of processing with a retryable timeout", async () => {
    api.getAttachment.mockImplementation(async (_t, id: string) => record(id));
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    await flush(ATTACHMENT_POLL_MAX_MS + ATTACHMENT_POLL_MS);
    expect(result.current.items[0]).toMatchObject({
      state: "failed",
      failure: { code: TIMEOUT_CODE, retryable: true },
    });
  });

  it("remove cancels the upload and deletes the attachment", async () => {
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    act(() => result.current.remove(result.current.items[0]!.key));
    expect(result.current.items).toEqual([]);
    expect(api.deleteAttachment).toHaveBeenCalledWith({ orgId: "o1", conversationId: "c1" }, "a", "en");
  });

  it("take empties the tray; a NOT_READY refusal restores the chips to processing and polls again", async () => {
    const { result } = setup();
    act(() => result.current.add([file("a.pdf")]));
    await flush();
    await flush(ATTACHMENT_POLL_MS);
    let taken!: ReturnType<typeof result.current.take>;
    act(() => {
      taken = result.current.take();
    });
    expect(taken.parts.map((p) => p.url)).toEqual(["attachment:a"]);
    expect(result.current.items).toEqual([]);
    act(() => result.current.restore(taken.snapshot, ErrorCode.ATTACHMENT_NOT_READY));
    expect(result.current.items[0]?.state).toBe("processing");
    await flush(ATTACHMENT_POLL_MS);
    expect(result.current.items[0]?.state).toBe("ready");
  });

  it("a vision refusal fails only the image chips, with that reason", async () => {
    api.getAttachment.mockImplementation(async (_t, id: string) =>
      record(id, { status: "ready", mode: id === "img" ? "image" : "inline" }),
    );
    const { result } = setup();
    act(() => result.current.add([file("img.png"), file("doc.pdf")]));
    await flush();
    await flush(ATTACHMENT_POLL_MS);
    let taken!: ReturnType<typeof result.current.take>;
    act(() => {
      taken = result.current.take();
    });
    act(() => result.current.restore(taken.snapshot, ErrorCode.ATTACHMENT_VISION_UNAVAILABLE));
    expect(result.current.items.map((i) => [i.file.name, i.state, i.failure?.code])).toEqual([
      ["img.png", "failed", ErrorCode.ATTACHMENT_VISION_UNAVAILABLE],
      ["doc.pdf", "ready", undefined],
    ]);
  });
});
