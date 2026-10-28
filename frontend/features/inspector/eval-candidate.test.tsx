import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { describeError } from "@/lib/notify";
import type { RunInspection } from "@/lib/core/types";
import en from "@/messages/en.json";
import vi_ from "@/messages/vi.json";

import { InspectorWaterfall } from "./InspectorWaterfall";

const notify = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), info: vi.fn(), problem: vi.fn() }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const ORG_ID = "9d3f0b0e-2c4a-4f6e-8a51-0d6c2d4e7a11";
const RUN_ID = "1ecd5ca9-0691-4b56-8423-71053446c4dd";
const REQUEST_ID = "req_4108c411-d1aa-4469-8556-87080013b0d7";
const T0 = Date.parse("2026-10-25T09:00:00Z");

function inspection(status: RunInspection["run"]["status"] = "completed"): RunInspection {
  return {
    run: {
      id: RUN_ID,
      conversationId: "13de5925-a2f5-4631-828b-804cda59f9f2",
      assistantMessageId: "d41d982c-b170-4329-b5b6-f19ad888a8fa",
      status,
      route: "kb",
      modelRef: "anthropic/claude-haiku-5.5",
      errorCode: "",
      inputTokens: 100,
      outputTokens: 20,
      costUsd: 0.00093,
      startedAt: new Date(T0).toISOString(),
      finishedAt: new Date(T0 + 10_000).toISOString(),
      requestId: REQUEST_ID,
    },
    steps: [],
    unpricedCalls: 0,
  };
}

function renderIn(locale: "vi" | "en", ui: ReactNode) {
  return render(
    <NextIntlClientProvider locale={locale} messages={locale === "vi" ? vi_ : en}>
      {ui}
    </NextIntlClientProvider>,
  );
}

const envelope = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
const candidate = { id: "c1", runId: RUN_ID, label: "good", createdAt: "2026-10-29T08:00:00Z" };

const fetchMock = vi.fn<typeof fetch>();

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  fetchMock.mockReset();
  vi.unstubAllGlobals();
  for (const spy of Object.values(notify)) spy.mockReset();
});

async function addAs(user: ReturnType<typeof userEvent.setup>, label: string, note?: string) {
  await user.click(screen.getByRole("button", { name: "Thêm vào eval dataset" }));
  await user.click(await screen.findByRole("radio", { name: label }));
  if (note) await user.type(screen.getByRole("textbox", { name: /Ghi chú/ }), note);
  await user.click(screen.getByRole("button", { name: "Thêm" }));
}

describe("EvalCandidateButton in the Inspector run summary", () => {
  it("renders for a completed run and is hidden for a running or failed run or without an org", () => {
    const { unmount } = renderIn(
      "vi",
      <InspectorWaterfall inspection={inspection()} stations={[]} orgId={ORG_ID} />,
    );
    expect(screen.getByRole("button", { name: "Thêm vào eval dataset" })).toBeInTheDocument();
    unmount();
    const running = renderIn(
      "vi",
      <InspectorWaterfall inspection={inspection("running")} stations={[]} orgId={ORG_ID} />,
    );
    expect(screen.queryByRole("button", { name: "Thêm vào eval dataset" })).not.toBeInTheDocument();
    running.unmount();
    const failed = renderIn(
      "vi",
      <InspectorWaterfall inspection={inspection("failed")} stations={[]} orgId={ORG_ID} />,
    );
    expect(screen.queryByRole("button", { name: "Thêm vào eval dataset" })).not.toBeInTheDocument();
    failed.unmount();
    renderIn("vi", <InspectorWaterfall inspection={inspection()} stations={[]} />);
    expect(screen.queryByRole("button", { name: "Thêm vào eval dataset" })).not.toBeInTheDocument();
  });

  it("posts only the label and the note, never the question or the answer", async () => {
    fetchMock.mockResolvedValue(envelope(201, { data: candidate }));
    const user = userEvent.setup();
    renderIn("vi", <InspectorWaterfall inspection={inspection()} stations={[]} orgId={ORG_ID} />);

    await addAs(user, "Tốt", " Đúng điều 5 ");

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    const [path, init] = fetchMock.mock.calls[0]!;
    expect(path).toBe(`/api/v1/orgs/${ORG_ID}/runs/${RUN_ID}/eval-candidate`);
    expect(init?.method).toBe("POST");
    const body = JSON.parse(String(init?.body)) as Record<string, unknown>;
    expect(body).toEqual({ label: "good", note: "Đúng điều 5" });
    expect(body).not.toHaveProperty("question");
    expect(body).not.toHaveProperty("answer");
    await waitFor(() => expect(notify.success).toHaveBeenCalledWith("Đã thêm vào eval dataset"));
  });

  it("does not offer Add until a label is chosen", async () => {
    const user = userEvent.setup();
    renderIn("vi", <InspectorWaterfall inspection={inspection()} stations={[]} orgId={ORG_ID} />);
    await user.click(screen.getByRole("button", { name: "Thêm vào eval dataset" }));
    expect(await screen.findByRole("button", { name: "Thêm" })).toBeDisabled();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("shows the already-added state on a 200 repeat", async () => {
    fetchMock.mockResolvedValue(envelope(200, { data: candidate }));
    const user = userEvent.setup();
    renderIn("vi", <InspectorWaterfall inspection={inspection()} stations={[]} orgId={ORG_ID} />);

    await addAs(user, "Chưa tốt");

    await waitFor(() => expect(notify.success).toHaveBeenCalledWith("Đã có trong eval dataset"));
    expect(notify.success).not.toHaveBeenCalledWith("Đã thêm vào eval dataset");
  });

  it("reports a failure through the error toast with the request id of the failed call", async () => {
    fetchMock.mockResolvedValue(
      envelope(500, { error: { code: "INTERNAL_ERROR", message: "x", requestId: REQUEST_ID } }),
    );
    const user = userEvent.setup();
    renderIn("vi", <InspectorWaterfall inspection={inspection()} stations={[]} orgId={ORG_ID} />);

    await addAs(user, "Cần xem");

    await waitFor(() => expect(notify.error).toHaveBeenCalledTimes(1));
    const failure = notify.error.mock.calls[0]![0] as ApiError;
    expect(failure).toBeInstanceOf(ApiError);
    expect(failure.requestId).toBe(REQUEST_ID);
    expect(describeError(failure, "vi").requestId).toBe(REQUEST_ID);
    expect(notify.success).not.toHaveBeenCalled();
  });
});
