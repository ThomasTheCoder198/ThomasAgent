import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import type { Widget } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";
import en from "@/messages/en.json";

import { WidgetTab } from "./components/WidgetTab";

const refresh = vi.fn();
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));
const putWidget = vi.fn();
const rotateWidgetKey = vi.fn();
const deleteWidget = vi.fn();
const listVisitors = vi.fn().mockResolvedValue({ items: [], nextCursor: null });
vi.mock("./api", () => ({
  putWidget: (...a: unknown[]) => putWidget(...a),
  rotateWidgetKey: (...a: unknown[]) => rotateWidgetKey(...a),
  deleteWidget: (...a: unknown[]) => deleteWidget(...a),
  listVisitors: (...a: unknown[]) => listVisitors(...a),
}));
const notify = { success: vi.fn(), error: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const SNIPPET =
  '<script async src="http://localhost:8085/widget/loader.js" data-widget-key="wk_abc"></script>';
const widget: Widget = {
  id: "w1",
  agentId: "a1",
  publicKey: "wk_abc",
  enabled: true,
  allowedOrigins: ["https://shop.example.com"],
  citationVisibility: "snippet",
  identityForm: "off",
  greeting: "Xin chào",
  accentColor: null,
  locale: "vi",
  dailyUsd: 5,
  visitorDailyUsd: null,
  retentionDays: 90,
  embedSnippet: SNIPPET,
  todaySpendUsd: 1.25,
  createdAt: "2026-11-04T00:00:00Z",
  updatedAt: "2026-11-04T00:00:00Z",
};

function mount(initial: Widget | null = widget, onStateChange = vi.fn()) {
  return render(
    <NextIntlClientProvider locale="en" messages={en}>
      <WidgetTab
        orgId="o1"
        agentId="a1"
        agentName="Bot"
        widget={{ ok: true, data: initial }}
        onStateChange={onStateChange}
      />
    </NextIntlClientProvider>,
  );
}

const save = () => screen.getByRole("button", { name: en.agents.save, hidden: true });
const originInput = () => screen.getByRole("textbox", { name: en.widget.originLabel });
const addOrigin = async (value: string) => {
  if (value) await userEvent.type(originInput(), value);
  await userEvent.click(screen.getByRole("button", { name: en.widget.originAdd }));
};
const originRows = () =>
  within(screen.getByRole("list", { name: en.widget.originsTitle })).queryAllByRole("listitem");

beforeEach(() => {
  vi.clearAllMocks();
});

it("hydrates the server-rendered widget controls without attribute mismatches", async () => {
  const element = (
    <NextIntlClientProvider locale="en" messages={en}>
      <WidgetTab orgId="o1" agentId="a1" agentName="Bot" widget={{ ok: true, data: widget }} />
    </NextIntlClientProvider>
  );
  const container = document.createElement("div");
  container.innerHTML = renderToString(element);
  document.body.append(container);
  const consoleError = vi.spyOn(console, "error").mockImplementation(() => undefined);
  const recoverableErrors: unknown[] = [];
  let root: ReturnType<typeof hydrateRoot> | undefined;
  try {
    await act(async () => {
      root = hydrateRoot(container, element, {
        onRecoverableError: (error) => recoverableErrors.push(error),
      });
    });
    expect(recoverableErrors).toEqual([]);
    expect(consoleError).not.toHaveBeenCalled();
    expect(within(container).getByRole("switch")).toBeChecked();
    await userEvent.click(within(container).getByRole("switch"));
    expect(within(container).getByRole("switch")).not.toBeChecked();
  } finally {
    await act(async () => root?.unmount());
    container.remove();
    consoleError.mockRestore();
  }
});

describe("WidgetTab empty state", () => {
  it("creates the widget with disabled defaults and then shows the form", async () => {
    putWidget.mockResolvedValue({ ...widget, enabled: false, allowedOrigins: [] });
    mount(null);
    await userEvent.click(screen.getByRole("button", { name: en.widget.emptyAction }));
    expect(putWidget).toHaveBeenCalledExactlyOnceWith(
      "o1",
      "a1",
      {
        enabled: false,
        allowedOrigins: [],
        citationVisibility: "snippet",
        identityForm: "off",
        greeting: "",
        accentColor: null,
        locale: "en",
        dailyUsd: null,
        visitorDailyUsd: null,
      },
      "en",
    );
    expect(await screen.findByText(SNIPPET)).toBeVisible();
    expect(notify.success).toHaveBeenCalledWith(en.widget.created);
  });

  it("offers a retry when the widget could not be loaded", () => {
    render(
      <NextIntlClientProvider locale="en" messages={en}>
        <WidgetTab
          orgId="o1"
          agentId="a1"
          agentName="Bot"
          widget={{ ok: false, message: "down", requestId: "req-1" }}
        />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText(en.widget.loadFailed)).toBeVisible();
    expect(screen.getByText("req-1")).toBeVisible();
    expect(screen.getByRole("button", { name: en.common.retry })).toBeVisible();
  });
});

describe("WidgetTab form", () => {
  it("prevents key rotation and deletion while settings are being saved", async () => {
    let finish!: (value: Widget) => void;
    putWidget.mockReturnValueOnce(
      new Promise<Widget>((resolve) => {
        finish = resolve;
      }),
    );
    mount();
    await userEvent.type(screen.getByRole("textbox", { name: en.widget.greetingLabel }), "!");
    await userEvent.click(save());
    expect(screen.getByRole("button", { name: en.widget.rotate })).toBeDisabled();
    expect(screen.getByRole("button", { name: en.widget.delete })).toBeDisabled();
    await act(async () => finish(widget));
  });

  it("shows the loaded editor after retry recovers from a service failure", () => {
    const view = (failed: boolean) => (
      <NextIntlClientProvider locale="en" messages={en}>
        <WidgetTab
          orgId="o1"
          agentId="a1"
          agentName="Bot"
          widget={failed ? { ok: false, message: "Unavailable" } : { ok: true, data: widget }}
        />
      </NextIntlClientProvider>
    );
    const { rerender } = render(view(true));
    expect(screen.getByText(en.widget.loadFailed)).toBeVisible();
    rerender(view(false));
    expect(screen.getByRole("textbox", { name: en.widget.greetingLabel })).toHaveValue(widget.greeting);
    expect(putWidget).not.toHaveBeenCalled();
  });

  it("can save unrelated edits when the stored cap is zero", async () => {
    putWidget.mockResolvedValue({ ...widget, dailyUsd: 0 });
    mount({ ...widget, dailyUsd: 0 });
    await userEvent.type(screen.getByRole("textbox", { name: en.widget.greetingLabel }), "!");
    expect(save()).toBeEnabled();
    await userEvent.click(save());
    expect(putWidget.mock.calls[0]?.[2]).toMatchObject({ dailyUsd: 0 });
  });

  it("keeps Save hidden until something changes, then saves the whole input", async () => {
    putWidget.mockResolvedValue({ ...widget, greeting: "Chào bạn", dailyUsd: 7.5, visitorDailyUsd: 0.5 });
    const onStateChange = vi.fn();
    mount(widget, onStateChange);
    expect(save().closest("[data-save-bar-visible]")).toBeNull();

    const greeting = screen.getByRole("textbox", { name: en.widget.greetingLabel });
    await userEvent.clear(greeting);
    await userEvent.type(greeting, "Chào bạn");
    const daily = screen.getByRole("textbox", { name: en.widget.dailyLabel });
    await userEvent.clear(daily);
    await userEvent.type(daily, "7,5");
    await userEvent.type(screen.getByRole("textbox", { name: en.widget.visitorLabel }), "0.5");
    await userEvent.click(screen.getByRole("radio", { name: new RegExp(en.widget.citation.viewer) }));
    expect(onStateChange).toHaveBeenLastCalledWith(true, false);

    await userEvent.click(save());
    expect(putWidget).toHaveBeenCalledExactlyOnceWith(
      "o1",
      "a1",
      {
        enabled: true,
        allowedOrigins: ["https://shop.example.com"],
        citationVisibility: "viewer",
        identityForm: "off",
        greeting: "Chào bạn",
        accentColor: null,
        locale: "vi",
        dailyUsd: 7.5,
        visitorDailyUsd: 0.5,
        retentionDays: 90,
      },
      "en",
    );
    await vi.waitFor(() => expect(notify.success).toHaveBeenCalledWith(en.widget.saved));
    expect(refresh).toHaveBeenCalled();
  });

  it("sends no cap when a cap field is emptied", async () => {
    putWidget.mockResolvedValue({ ...widget, dailyUsd: null });
    mount();
    await userEvent.clear(screen.getByRole("textbox", { name: en.widget.dailyLabel }));
    await userEvent.click(save());
    expect(putWidget.mock.calls[0]?.[2]).toMatchObject({ dailyUsd: null, visitorDailyUsd: null });
  });

  it("blocks Save on a bad cap, retention or colour with field messages", async () => {
    mount();
    const daily = screen.getByRole("textbox", { name: en.widget.dailyLabel });
    await userEvent.clear(daily);
    await userEvent.type(daily, "-3");
    expect(screen.getByText(en.widget.capErrors.invalid)).toBeVisible();
    const retention = screen.getByRole("textbox", { name: en.widget.retentionLabel });
    await userEvent.clear(retention);
    await userEvent.type(retention, "0");
    expect(screen.getByText(en.widget.retentionErrors.range)).toBeVisible();
    await userEvent.type(screen.getByRole("textbox", { name: en.widget.accentLabel }), "#12");
    expect(screen.getByText(en.widget.accentInvalid)).toBeVisible();
    expect(save()).toBeDisabled();
    expect(putWidget).not.toHaveBeenCalled();
  });

  it("discards back to the saved settings", async () => {
    mount();
    const greeting = screen.getByRole("textbox", { name: en.widget.greetingLabel });
    await userEvent.type(greeting, "!!!");
    await userEvent.click(screen.getByRole("button", { name: en.agents.discard }));
    expect(greeting).toHaveValue("Xin chào");
  });
});

describe("WidgetTab origins", () => {
  it("adds a normalized origin and removes one", async () => {
    mount();
    await addOrigin("HTTPS://Blog.Example.com:443");
    expect(
      within(screen.getByRole("list", { name: en.widget.originsTitle })).getByText(
        "https://blog.example.com",
      ),
    ).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Remove https://shop.example.com" }));
    expect(screen.queryByText("https://shop.example.com")).toBeNull();
  });

  it("shows the problem under the add field and keeps the list unchanged", async () => {
    mount();
    await addOrigin("http://example.com");
    expect(screen.getByText(en.widget.originErrors.insecure)).toBeVisible();
    await userEvent.clear(originInput());
    await addOrigin("https://shop.example.com");
    expect(screen.getByText(en.widget.originErrors.duplicate)).toBeVisible();
    expect(originRows()).toHaveLength(1);
  });

  it("cannot be enabled without an origin, and removing the last one switches it off", async () => {
    mount({ ...widget, enabled: false, allowedOrigins: [] });
    const toggle = () => screen.getByRole("switch", { name: en.widget.enabledLabel });
    expect(toggle()).toBeDisabled();
    expect(screen.getByText(en.widget.originsEmpty)).toBeVisible();
    await addOrigin("https://a.example.com");
    expect(toggle()).toBeEnabled();
    await userEvent.click(toggle());
    expect(toggle()).toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Remove https://a.example.com" }));
    expect(toggle()).not.toBeChecked();
  });

  it("maps core's WIDGET_ORIGIN_INVALID details.origin to that row", async () => {
    putWidget.mockRejectedValueOnce(new ApiError(ErrorCode.WIDGET_ORIGIN_INVALID, "bad", 400, { origin: 1 }));
    mount();
    await addOrigin("https://second.example.com");
    await userEvent.click(save());
    const rows = originRows();
    expect(within(rows[1] as HTMLElement).getByText(en.widget.originErrors.server)).toBeVisible();
    expect(within(rows[0] as HTMLElement).queryByText(en.widget.originErrors.server)).toBeNull();
    expect(notify.error).toHaveBeenCalled();
    // Editing the list clears the stale row error.
    await userEvent.click(screen.getByRole("button", { name: "Remove https://second.example.com" }));
    expect(screen.queryByText(en.widget.originErrors.server)).toBeNull();
  });

  it("shows core's VALIDATION_FAILED field rejection on the greeting", async () => {
    putWidget.mockRejectedValueOnce(
      new ApiError(ErrorCode.VALIDATION_FAILED, "bad", 400, {
        fields: [{ field: "greeting", code: "TOO_LARGE" }],
      }),
    );
    mount();
    await userEvent.type(screen.getByRole("textbox", { name: en.widget.greetingLabel }), "x");
    await userEvent.click(save());
    expect(await screen.findByText(en.widget.greetingTooLong)).toBeVisible();
  });
});

describe("WidgetTab embed snippet", () => {
  it("copies the snippet and says so", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    mount();
    await userEvent.click(screen.getByRole("button", { name: en.widget.embedCopy }));
    expect(writeText).toHaveBeenCalledExactlyOnceWith(SNIPPET);
    expect(notify.success).toHaveBeenCalledWith(en.widget.embedCopied);
  });

  it("explains an embed that cannot work yet", () => {
    mount({ ...widget, enabled: false });
    expect(screen.getByText(en.widget.embedOff)).toBeVisible();
  });

  it("rotates the key only after a confirm that warns existing embeds stop working", async () => {
    rotateWidgetKey.mockResolvedValue({
      ...widget,
      publicKey: "wk_new",
      embedSnippet: SNIPPET.replace("wk_abc", "wk_new"),
    });
    mount();
    await userEvent.click(screen.getByRole("button", { name: en.widget.rotate }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText(en.widget.rotateConfirmBody)).toBeVisible();
    expect(rotateWidgetKey).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: en.widget.rotateConfirmAction }));
    expect(rotateWidgetKey).toHaveBeenCalledExactlyOnceWith("o1", "a1", "en");
    expect(await screen.findByText(/wk_new/)).toBeVisible();
    expect(notify.success).toHaveBeenCalledWith(en.widget.rotated);
  });

  it("keeps the key when the rotate confirm is cancelled", async () => {
    mount();
    await userEvent.click(screen.getByRole("button", { name: en.widget.rotate }));
    const dialog = await screen.findByRole("alertdialog");
    await userEvent.click(within(dialog).getByRole("button", { name: en.kb.cancel }));
    expect(rotateWidgetKey).not.toHaveBeenCalled();
  });
});

describe("WidgetTab delete", () => {
  it("states that conversations are erased and returns to the empty state", async () => {
    deleteWidget.mockResolvedValue({ removedConversations: 3 });
    mount();
    await userEvent.click(screen.getByRole("button", { name: en.widget.delete }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText(en.widget.deleteConfirmBody)).toBeVisible();
    await userEvent.click(within(dialog).getByRole("button", { name: en.common.delete }));
    expect(deleteWidget).toHaveBeenCalledExactlyOnceWith("o1", "a1", "en");
    expect(await screen.findByRole("button", { name: en.widget.emptyAction })).toBeVisible();
  });
});

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
