import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ChatAttachment } from "./contract";
import { useConversationAttachments } from "./useConversationAttachments";

vi.mock("next-intl", () => ({ useLocale: () => "vi" }));
const listAttachments = vi.fn();
vi.mock("./api", () => ({ listAttachments: (...a: unknown[]) => listAttachments(...a) }));

const record = (id: string, status: ChatAttachment["status"] = "ready"): ChatAttachment => ({
  id,
  conversationId: "c1",
  name: `${id}.pdf`,
  mediaType: "application/pdf",
  sizeBytes: 3,
  status,
  mode: "inline",
  pageCount: 2,
  errorCode: null,
  createdAt: "2026-11-22T00:00:00Z",
  expiresAt: "2026-12-22T00:00:00Z",
});

beforeEach(() => listAttachments.mockReset());

describe("useConversationAttachments", () => {
  it("maps attachment ids to their record; an id missing from the list is expired", async () => {
    listAttachments.mockResolvedValue([record("a"), record("b", "expired")]);
    const { result } = renderHook(() => useConversationAttachments("o1", "c1", true));
    expect(result.current.statusOf("a")).toBe("loading");
    await waitFor(() => expect(result.current.statusOf("a")).toMatchObject({ id: "a", status: "ready" }));
    expect(result.current.statusOf("b")).toBe("expired");
    expect(result.current.statusOf("gone")).toBe("expired");
    expect(result.current.count).toBe(1);
    expect(listAttachments).toHaveBeenCalledWith(
      { orgId: "o1", conversationId: "c1" },
      "vi",
      expect.any(AbortSignal),
    );
  });

  it("never calls a file expired when the list could not be read", async () => {
    listAttachments.mockRejectedValueOnce(new Error("down"));
    const { result } = renderHook(() => useConversationAttachments("o1", "c1", true));
    await act(async () => {});
    expect(result.current.statusOf("a")).toBe("unknown");
  });

  it("files sent from this tab after the read are known, not expired", async () => {
    listAttachments.mockResolvedValue([]);
    const { result } = renderHook(() => useConversationAttachments("o1", "c1", true));
    await waitFor(() => expect(result.current.statusOf("new")).toBe("expired"));
    act(() => result.current.remember([record("new")]));
    expect(result.current.statusOf("new")).toMatchObject({ id: "new" });
    expect(result.current.count).toBe(1);
  });

  it("a new chat makes no request", () => {
    const { result } = renderHook(() => useConversationAttachments("o1", "c1", false));
    expect(listAttachments).not.toHaveBeenCalled();
    expect(result.current.count).toBe(0);
  });
});
