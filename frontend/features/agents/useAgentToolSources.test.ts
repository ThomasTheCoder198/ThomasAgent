import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import type { AgentToolSources, AppSummary } from "@/lib/core/types";
import { useAgentToolSources } from "./useAgentToolSources";
import { previewSourceOptions } from "./source-options";

vi.mock("./source-options", () => ({ previewSourceOptions: vi.fn() }));

const { save, refresh, notify } = vi.hoisted(() => ({
  save: vi.fn(),
  refresh: vi.fn(),
  notify: { success: vi.fn(), error: vi.fn() },
}));
vi.mock("@/features/tools/api", () => ({ setAgentSources: save }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));
vi.mock("next-intl", () => ({ useLocale: () => "en", useTranslations: () => (key: string) => key }));
const initial: AgentToolSources = { sourceIds: ["s1", "unlisted"], toolCount: 9, maxTools: 40 };
const apps = [
  { sourceId: "s1", toolCount: 2 },
  { sourceId: "s2", toolCount: 5 },
] as AppSummary[];
beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(previewSourceOptions).mockResolvedValue({ toolCount: 12, maxTools: 40 });
});
it("does not toggle unavailable sources even through the draft API", () => {
  const { result } = renderHook(() =>
    useAgentToolSources("o1", "a1", [{ sourceId: "mcp", toolCount: 2, disabled: true }], {
      sourceIds: ["mcp"],
      toolCount: 6,
      maxTools: 40,
    }),
  );
  act(() => result.current.toggle("mcp"));
  expect(result.current.sourceIds).toEqual(["mcp"]);
  expect(result.current.dirty).toBe(false);
});
it("adopts refreshed server budgets when clean while preserving unsaved selections", async () => {
  vi.mocked(previewSourceOptions).mockResolvedValue({ toolCount: 17, maxTools: 42 });
  const { result, rerender } = renderHook(({ fresh }) => useAgentToolSources("o1", "a1", apps, fresh), {
    initialProps: { fresh: initial },
  });
  rerender({ fresh: { ...initial, toolCount: 12, maxTools: 42 } });
  expect(result.current.toolCount).toBe(12);
  act(() => result.current.toggle("s2"));
  rerender({ fresh: { ...initial, toolCount: 10, maxTools: 42 } });
  expect(result.current.sourceIds).toContain("s2");
  await waitFor(() => expect(result.current.toolCount).toBe(17));
  act(() => result.current.discard());
  expect(result.current.toolCount).toBe(10);
});
it("previews added and removed sources from the server baseline and discards", async () => {
  const { result } = renderHook(() => useAgentToolSources("o1", "a1", apps, initial));
  act(() => result.current.toggle("s1"));
  act(() => result.current.toggle("s2"));
  expect(result.current.toolCount).toBe(9);
  await waitFor(() => expect(result.current.toolCount).toBe(12));
  expect(result.current.sourceIds).toContain("unlisted");
  act(() => result.current.discard());
  expect(result.current.dirty).toBe(false);
  expect(result.current.toolCount).toBe(9);
});
it("freezes edits and prevents duplicate saves; adopts the authoritative response and refreshes", async () => {
  let resolve!: (value: AgentToolSources) => void;
  save.mockReturnValueOnce(
    new Promise<AgentToolSources>((r) => {
      resolve = r;
    }),
  );
  const { result } = renderHook(() => useAgentToolSources("o1", "a1", apps, initial));
  act(() => result.current.toggle("s2"));
  let pending!: Promise<boolean>;
  act(() => {
    pending = result.current.persist();
  });
  expect(result.current.saving).toBe(true);
  act(() => {
    result.current.toggle("s1");
    result.current.discard();
  });
  await act(() => result.current.persist());
  expect(save).toHaveBeenCalledTimes(1);
  expect(save).toHaveBeenCalledWith("o1", "a1", ["s1", "unlisted", "s2"], "en");
  await act(async () => {
    resolve({ sourceIds: ["s1", "unlisted", "s2"], toolCount: 11, maxTools: 40 });
    await pending;
  });
  expect(result.current.toolCount).toBe(11);
  expect(result.current.dirty).toBe(false);
  expect(notify.success).toHaveBeenCalledWith("toolsSaved");
  expect(refresh).toHaveBeenCalledTimes(1);
});
it("blocks over-cap requests even when persist is called directly", async () => {
  vi.mocked(previewSourceOptions).mockResolvedValue({ toolCount: 14, maxTools: 10 });
  const { result } = renderHook(() => useAgentToolSources("o1", "a1", apps, { ...initial, maxTools: 10 }));
  act(() => result.current.toggle("s2"));
  await waitFor(() => expect(result.current.canSave).toBe(false));
  await act(() => result.current.persist());
  expect(save).not.toHaveBeenCalled();
});
