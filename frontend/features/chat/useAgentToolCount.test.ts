import { renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { useAgentToolCount } from "./useAgentToolCount";

vi.mock("next-intl", () => ({ useLocale: () => "vi" }));
const onError = vi.hoisted(() => vi.fn());
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ error: onError }) }));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

it("uses the Agent Tools total (KB plus enabled App tools), and follows the selected Agent", async () => {
  const fetchMock = vi.fn(async (url: string) =>
    Response.json({
      data: {
        sourceIds: ["app-source"],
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

it("reports count load failures with the request id and never substitutes a guessed count", async () => {
  vi.stubGlobal("fetch", async () =>
    Response.json(
      { error: { code: "INTERNAL_ERROR", message: "x", requestId: "req_count" } },
      { status: 500 },
    ),
  );
  const { result } = renderHook(() => useAgentToolCount("o1", "a1"));
  await waitFor(() =>
    expect(onError).toHaveBeenCalledWith(expect.objectContaining({ requestId: "req_count" })),
  );
  expect(result.current).toBeUndefined();
});
