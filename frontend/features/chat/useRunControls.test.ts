import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { notifyProblem } from "@/lib/notify";

import { steerRun, stopRun } from "./api";
import type { ChatMessage } from "./contract";
import { useRunControls } from "./useRunControls";
import type { useRunState } from "./useRunRecord";

vi.mock("next-intl", () => ({ useLocale: () => "vi", useTranslations: () => (key: string) => key }));
vi.mock("./api", () => ({ steerRun: vi.fn(), stopRun: vi.fn() }));
vi.mock("@/lib/notify", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/notify")>()),
  notifyProblem: vi.fn(),
}));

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

  it("recovers a missing parked Stop and shows a localized notice with the request ID", async () => {
    const failure = new ApiError(ErrorCode.NOT_FOUND, "raw", 404, undefined, "req_stale_stop");
    vi.mocked(stopRun).mockRejectedValueOnce(failure);
    const parkedRun = { ...run, setStreamError: vi.fn() };
    const onError = vi.fn();
    const { result } = renderHook(() =>
      useRunControls({
        orgId: "org",
        busy: false,
        approvalPending: true,
        messages: [assistant("a1", "run-1")],
        setMessages: vi.fn(),
        abort: vi.fn(),
        requestId: () => undefined,
        run: parkedRun,
        onError,
      }),
    );
    await act(() => result.current.stop());
    expect(parkedRun.setStreamError).toHaveBeenCalledWith(
      expect.objectContaining({ code: ErrorCode.RUN_NOT_ACTIVE, requestId: "req_stale_stop" }),
    );
    expect(notifyProblem).toHaveBeenCalledWith(
      "approvalStale",
      expect.objectContaining({
        props: expect.objectContaining({
          children: expect.arrayContaining([
            expect.objectContaining({
              props: expect.objectContaining({ children: "req_stale_stop" }),
            }),
          ]),
        }),
      }),
    );
    expect(onError).not.toHaveBeenCalled();
  });

  describe("Stop on a parked run answered with 202", () => {
    function parked() {
      const parkedRun = { setLastRun: vi.fn(), setStreamError: vi.fn() };
      const setMessages = vi.fn();
      const onError = vi.fn();
      const { result } = renderHook(() =>
        useRunControls({
          orgId: "org",
          busy: false,
          approvalPending: true,
          messages: [assistant("a1", "run-1")],
          setMessages,
          abort: vi.fn(),
          requestId: () => "req_chat",
          run: parkedRun as unknown as ReturnType<typeof useRunState>,
          onError,
        }),
      );
      return { result, parkedRun, setMessages, onError };
    }

    it.each(["resumed", "completed", "failed"] as const)(
      "reads the thread again and explains it when the run is already %s",
      async (status) => {
        vi.mocked(stopRun).mockResolvedValueOnce({ runId: "run-1", status, requestId: "req_stale_202" });
        const { result, parkedRun, setMessages, onError } = parked();
        await act(() => result.current.stop());
        expect(parkedRun.setStreamError).toHaveBeenCalledWith(
          expect.objectContaining({ code: ErrorCode.RUN_NOT_ACTIVE, requestId: "req_stale_202" }),
        );
        expect(notifyProblem).toHaveBeenCalledWith(
          "approvalStale",
          expect.objectContaining({
            props: expect.objectContaining({
              children: expect.arrayContaining([
                expect.objectContaining({ props: expect.objectContaining({ children: "req_stale_202" }) }),
              ]),
            }),
          }),
        );
        // Nothing here says the run was stopped: it was settled elsewhere, and the stored thread tells how.
        expect(parkedRun.setLastRun).not.toHaveBeenCalled();
        expect(setMessages).not.toHaveBeenCalled();
        expect(onError).not.toHaveBeenCalled();
      },
    );

    it("keeps the plain Stopped state when this Stop cancelled the run", async () => {
      vi.mocked(stopRun).mockResolvedValueOnce({ runId: "run-1", status: "cancelled", requestId: "req_ok" });
      const { result, parkedRun, setMessages } = parked();
      await act(() => result.current.stop());
      expect(parkedRun.setLastRun).toHaveBeenCalledWith(expect.objectContaining({ status: "cancelled" }));
      expect(setMessages).toHaveBeenCalled();
      expect(parkedRun.setStreamError).not.toHaveBeenCalled();
      expect(notifyProblem).not.toHaveBeenCalled();
    });
  });
});
