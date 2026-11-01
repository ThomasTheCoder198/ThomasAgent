import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { steerRun, stopRun } from "./api";
import type { ChatMessage } from "./contract";
import { useRunControls } from "./useRunControls";
import type { useRunState } from "./useRunRecord";

vi.mock("next-intl", () => ({ useLocale: () => "vi" }));
vi.mock("./api", () => ({ steerRun: vi.fn(), stopRun: vi.fn() }));

const user = (id: string): ChatMessage => ({ id, role: "user", parts: [{ type: "text", text: "hỏi" }] });
const assistant = (id: string, runId: string): ChatMessage => ({
  id,
  role: "assistant",
  parts: [{ type: "text", text: "đáp" }],
  metadata: { runId },
});

const run = { setLastRun: vi.fn() } as unknown as ReturnType<typeof useRunState>;

function controls(busy: boolean, messages: ChatMessage[]) {
  return renderHook(() =>
    useRunControls({
      orgId: "org",
      busy,
      messages,
      setMessages: vi.fn(),
      abort: vi.fn(async () => undefined),
      requestId: () => "req",
      run,
      onError: vi.fn(),
    }),
  );
}

describe("useRunControls", () => {
  beforeEach(() => vi.clearAllMocks());

  it("steers the run that is streaming, by the id of its own assistant message", async () => {
    const { result } = controls(true, [
      user("u1"),
      assistant("a1", "run-1"),
      user("u2"),
      assistant("a2", "run-2"),
    ]);
    expect(result.current.canSteer).toBe(true);
    await act(() => result.current.steer("ngắn thôi"));
    expect(steerRun).toHaveBeenCalledWith("org", "run-2", "ngắn thôi", "vi");
  });

  it("has nothing to steer between sending a question and the run id streaming in", async () => {
    // The new run's assistant message only exists once `start` arrives; the one before it belongs to a finished run.
    const { result } = controls(true, [user("u1"), assistant("a1", "run-1"), user("u2")]);
    expect(result.current.canSteer).toBe(false);
    await act(() => result.current.steer("ngắn thôi"));
    expect(steerRun).not.toHaveBeenCalled();
  });

  it("does not stop the finished run of the previous question before the new run id arrives", async () => {
    const { result } = controls(true, [user("u1"), assistant("a1", "run-1"), user("u2")]);
    await act(() => result.current.stop());
    expect(stopRun).not.toHaveBeenCalled();
  });

  it("cannot steer when nothing is streaming", () => {
    const { result } = controls(false, [user("u1"), assistant("a1", "run-1")]);
    expect(result.current.canSteer).toBe(false);
  });
});
