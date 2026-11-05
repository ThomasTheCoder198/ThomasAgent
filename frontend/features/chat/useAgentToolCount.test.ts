import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { useAgentToolCount } from "./useAgentToolCount";
import { toast } from "sonner";

vi.mock("next-intl", () => ({ useLocale: () => "vi" }));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

it("clears a stale total on failure and recovers on focus without a toast", async () => {
  const notifyError = vi.spyOn(toast, "error");
  const fetchMock = vi.fn().mockResolvedValue(Response.json({ data: { toolCount: 6 } }));
  vi.stubGlobal("fetch", fetchMock);
  const { result } = renderHook(() => useAgentToolCount("o1", "a1"));
  await waitFor(() => expect(result.current).toBe(6));
  fetchMock.mockResolvedValue(
    Response.json(
      { error: { code: "MCP_DESTINATION_REJECTED", message: "x", requestId: "req_blocked" } },
      { status: 400 },
    ),
  );
  act(() => window.dispatchEvent(new Event("focus")));
  await waitFor(() => expect(result.current).toMatchObject({ requestId: "req_blocked" }));
  fetchMock.mockResolvedValue(Response.json({ data: { toolCount: 5 } }));
  act(() => window.dispatchEvent(new Event("focus")));
  await waitFor(() => expect(result.current).toBe(5));
  expect(notifyError).not.toHaveBeenCalled();
});

it("uses the Agent Tools total across all source kinds, and follows the selected Agent", async () => {
  const fetchMock = vi.fn(async (url: string) =>
    Response.json({
      data: {
        sourceIds: ["app-source", "mcp-source", "future-source"],
        toolCount: url.includes("a2") ? 8 : 6,
        maxTools: 40,
      },
    }),
  );
  vi.stubGlobal("fetch", fetchMock);
  const { result, rerender } = renderHook(({ agentId }) => useAgentToolCount("o1", agentId), {
    initialProps: { agentId: "a1" },
  });
  await waitFor(() => expect(result.current).toBe(6));
  expect(fetchMock).toHaveBeenCalledWith(
    expect.stringContaining("/agents/a1/tool-sources"),
    expect.anything(),
  );
  rerender({ agentId: "a2" });
  expect(result.current).toBeUndefined();
  await waitFor(() => expect(result.current).toBe(8));
});

it("ignores a previous Agent's late count", async () => {
  let finish!: (response: Response) => void;
  const delayed = new Promise<Response>((resolve) => {
    finish = resolve;
  });
  vi.stubGlobal("fetch", (url: string) =>
    url.includes("a1") ? delayed : Promise.resolve(Response.json({ data: { toolCount: 7 } })),
  );
  const { result, rerender } = renderHook(({ agentId }) => useAgentToolCount("o1", agentId), {
    initialProps: { agentId: "a1" },
  });
  rerender({ agentId: "a2" });
  await waitFor(() => expect(result.current).toBe(7));
  finish(Response.json({ data: { toolCount: 6 } }));
  await waitFor(() => expect(result.current).toBe(7));
});

it("marks a failed count load unavailable for inline display, with no toast and no guessed count", async () => {
  const notifyError = vi.spyOn(toast, "error");
  vi.stubGlobal("fetch", async () =>
    Response.json(
      { error: { code: "INTERNAL_ERROR", message: "x", requestId: "req_count" } },
      { status: 500 },
    ),
  );
  const { result } = renderHook(() => useAgentToolCount("o1", "a1"));
  await waitFor(() => expect(result.current).toMatchObject({ requestId: "req_count" }));
  expect(notifyError).not.toHaveBeenCalled();
});

it("refreshes on focus and returning to a visible tab, without polling or listening after unmount", async () => {
  let count = 6;
  const fetchMock = vi.fn(async () => Response.json({ data: { toolCount: count } }));
  vi.stubGlobal("fetch", fetchMock);
  const { result, unmount } = renderHook(() => useAgentToolCount("o1", "a1"));
  await waitFor(() => expect(result.current).toBe(6));
  count = 5;
  act(() => window.dispatchEvent(new Event("focus")));
  await waitFor(() => expect(result.current).toBe(5));
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
  act(() => document.dispatchEvent(new Event("visibilitychange")));
  expect(fetchMock).toHaveBeenCalledTimes(2);
  count = 4;
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  act(() => document.dispatchEvent(new Event("visibilitychange")));
  await waitFor(() => expect(result.current).toBe(4));
  unmount();
  act(() => window.dispatchEvent(new Event("focus")));
  expect(fetchMock).toHaveBeenCalledTimes(3);
  vi.restoreAllMocks();
});

it("ignores an older count arriving after a focus refresh", async () => {
  let finish!: (response: Response) => void;
  const fetchMock = vi
    .fn()
    .mockImplementationOnce(
      () =>
        new Promise<Response>((resolve) => {
          finish = resolve;
        }),
    )
    .mockResolvedValue(Response.json({ data: { toolCount: 5 } }));
  vi.stubGlobal("fetch", fetchMock);
  const { result } = renderHook(() => useAgentToolCount("o1", "a1"));
  act(() => window.dispatchEvent(new Event("focus")));
  await waitFor(() => expect(result.current).toBe(5));
  await act(async () => finish(Response.json({ data: { toolCount: 6 } })));
  expect(result.current).toBe(5);
});
