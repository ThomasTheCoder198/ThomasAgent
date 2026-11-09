import { afterEach, describe, expect, it, vi } from "vitest";
import { mountApp } from "../src/frame/ui/app";
import type { FrameServices } from "../src/frame/ui/app";
import { pickLocale } from "../src/frame/i18n";
import { WidgetError, errorMessage } from "../src/frame/client/api";
import type { ChatClient, ChatMessage, ChatState } from "../src/frame/client/chat-client";
import type { WidgetConfigPublic } from "../src/types";
import { ErrorCode } from "../../frontend/lib/errors/codes.gen";

const config: WidgetConfigPublic = {
  agentName: "Trợ lý",
  greeting: "Xin chào!",
  accentColor: "#0a7d3c",
  locale: "vi",
  identityForm: "off",
  citationVisibility: "snippet",
};

class FakeClient implements ChatClient {
  state: ChatState = { messages: [], status: "ready", requiresIdentity: false };
  private listeners = new Set<(s: ChatState) => void>();
  send = vi.fn<(text: string) => Promise<void>>(async () => undefined);
  stop = vi.fn(async () => undefined);
  load = vi.fn<(id: string) => Promise<void>>(async () => undefined);
  reset = vi.fn(() => undefined);
  onChange(listener: (s: ChatState) => void) {
    this.listeners.add(listener);
    listener(this.state);
    return () => this.listeners.delete(listener);
  }
  set(next: Partial<ChatState>) {
    this.state = { ...this.state, ...next };
    for (const l of this.listeners) l(this.state);
  }
}

const source = (n: number, section: string[], extra: Record<string, unknown> = {}) => ({
  type: "source-document",
  sourceId: `S${n}`,
  providerMetadata: {
    thomas: {
      n,
      title: "Quy chế",
      fileName: "q.pdf",
      section,
      pageStart: 4,
      pageEnd: 4,
      snippet: `Đoạn trích ${n}.`,
      ...extra,
    },
  },
});
const assistant = (text: string, parts: Array<Record<string, unknown>> = []): ChatMessage => ({
  id: "a1",
  role: "assistant",
  parts: [...parts, { type: "text", text }],
});
const user = (text: string): ChatMessage => ({
  id: "u1",
  role: "user",
  parts: [{ type: "text", text }],
});

const mounts: Array<() => void> = [];
function setup(
  options: { config?: Partial<WidgetConfigPublic>; services?: Partial<FrameServices> } = {},
) {
  const root = document.createElement("div");
  document.body.append(root);
  const client = new FakeClient();
  const services: FrameServices = {
    saveIdentity: vi.fn(async () => undefined),
    eraseVisitor: vi.fn(async () => undefined),
    loadPreview: vi.fn(async () => ({ blocks: [] })),
    close: vi.fn(),
    unread: vi.fn(),
    ...options.services,
  };
  const app = mountApp(root, {
    client,
    config: { ...config, ...options.config },
    locale: "vi",
    services,
    needsIdentity: false,
  });
  mounts.push(() => {
    app.dispose();
    root.remove();
  });
  return { root, client, services, app };
}
afterEach(() => {
  for (const unmount of mounts.splice(0)) unmount();
  sessionStorage.clear();
});
const click = (el: Element | null) => (el as HTMLElement).click();
const q = <T extends Element>(root: ParentNode, sel: string) => root.querySelector<T>(sel);

describe("frame rendering", () => {
  it("shows the greeting, the agent name and the accent colour", () => {
    const { root } = setup();
    expect(root.textContent).toContain("Xin chào!");
    expect(q(root, "header")?.textContent).toContain("Trợ lý");
    expect(root.style.getPropertyValue("--accent")).toBe("#0a7d3c");
  });

  it("ignores an accent that is not a hex colour", () => {
    const { root } = setup({ config: { accentColor: "red;background:url(x)" } });
    expect(root.style.getPropertyValue("--accent")).toBe("");
  });

  it("renders a stored conversation, markdown included", () => {
    const { root, client } = setup();
    client.set({ messages: [user("Nghỉ phép?"), assistant("**12 ngày** phép.")] });
    expect(root.textContent).toContain("Nghỉ phép?");
    expect(q(root, "strong")?.textContent).toBe("12 ngày");
    expect(q(root, '[data-role="user"]')).not.toBeNull();
  });

  it("neutralises hostile markdown from the model", () => {
    const { root, client } = setup();
    client.set({
      messages: [
        assistant("<img src=x onerror=alert(1)> [bad](javascript:alert(1)) <script>x</script>"),
      ],
    });
    expect(q(root, "img, script, [onerror]")).toBeNull();
    expect(q(root, 'a[href^="javascript:"]')).toBeNull();
  });

  it("opens links in a new tab without leaking the opener", () => {
    const { root, client } = setup();
    client.set({ messages: [assistant("[doc](https://example.com/a)")] });
    const a = q<HTMLAnchorElement>(root, "a");
    expect(a?.target).toBe("_blank");
    expect(a?.rel).toContain("noopener");
  });
});

describe("citations (direction A pills)", () => {
  const parts = [
    source(1, ["Nghỉ phép năm"]),
    source(2, ["Nghỉ phép năm"]),
    source(3, ["Lương", "Làm thêm giờ"]),
  ];

  it("turns [n] into a pill with the section name, collapses repeats to ×N", () => {
    const { root, client } = setup();
    client.set({ messages: [assistant("Có 12 ngày [1][2]. Thêm giờ 150% [3].", parts)] });
    const pills = [...root.querySelectorAll<HTMLButtonElement>("button.pill")];
    expect(pills.map((p) => p.textContent)).toEqual(["Nghỉ phép năm×2", "Làm thêm giờ"]);
    expect(pills[0]?.getAttribute("aria-label")).toContain("Nghỉ phép năm");
  });

  it("glues the pill to the word before it", () => {
    const { root, client } = setup();
    client.set({ messages: [assistant("Có 12 ngày [1].", parts)] });
    const pill = q(root, "button.pill");
    expect(pill?.previousSibling?.textContent?.endsWith("⁠")).toBe(true);
  });

  it("leaves a marker with no source as plain text", () => {
    const { root, client } = setup();
    client.set({ messages: [assistant("Có [9].", parts)] });
    expect(q(root, "button.pill")).toBeNull();
    expect(root.textContent).toContain("[9]");
  });

  it("understands [n.k] markers", () => {
    const { root, client } = setup();
    client.set({ messages: [assistant("Có [1.2].", parts)] });
    expect(q(root, "button.pill")?.textContent).toBe("Nghỉ phép năm");
  });

  it("opens the snippet sheet on tap, closes on Escape and returns focus", () => {
    const { root, client } = setup();
    client.set({ messages: [assistant("Có 12 ngày [1].", parts)] });
    const pill = q<HTMLButtonElement>(root, "button.pill");
    pill?.focus();
    click(pill);
    const sheet = q(root, '[role="dialog"]');
    expect(sheet?.textContent).toContain("Đoạn trích 1.");
    expect(sheet?.textContent).toContain("Quy chế");
    expect(sheet?.textContent).toContain("4");
    root.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(q(root, '[role="dialog"]')).toBeNull();
    expect(document.activeElement).toBe(pill);
  });

  it("offers the document viewer only for viewer widgets and highlights cited blocks", async () => {
    const locator = { fileId: "f1", blockIds: ["b2"] };
    const viewerParts = [source(1, ["Nghỉ phép năm"], locator)];
    const loadPreview = vi.fn(async () => ({
      blocks: [
        { blockId: "b1", text: "Trước." },
        { blockId: "b2", text: "Được trích." },
      ],
    }));
    const { root, client } = setup({
      config: { citationVisibility: "viewer" },
      services: { loadPreview },
    });
    client.set({ conversationId: "c1", messages: [assistant("Có [1].", viewerParts)] });
    click(q(root, "button.pill"));
    click(q(root, "[data-action=viewer]"));
    await vi.waitFor(() => expect(root.querySelectorAll("[data-block]").length).toBe(2));
    expect(loadPreview).toHaveBeenCalledWith("c1", 1);
    expect(q(root, 'mark[data-block="b2"]')?.textContent).toBe("Được trích.");
    expect(q(root, 'mark[data-block="b1"]')).toBeNull();
  });

  it("hides the viewer button for snippet widgets", () => {
    const { root, client } = setup();
    client.set({ conversationId: "c1", messages: [assistant("Có [1].", parts)] });
    click(q(root, "button.pill"));
    expect(q(root, "[data-action=viewer]")).toBeNull();
  });
});

describe("composer", () => {
  const type = (root: HTMLElement, value: string) => {
    const box = q<HTMLTextAreaElement>(root, "textarea")!;
    box.value = value;
    box.dispatchEvent(new Event("input", { bubbles: true }));
    return box;
  };
  const key = (box: HTMLElement, init: KeyboardEventInit) =>
    box.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...init }));

  it("sends on Enter, not on Shift+Enter, and clears the box", () => {
    const { root, client } = setup();
    const box = type(root, "xin chào");
    key(box, { key: "Enter", shiftKey: true });
    expect(client.send).not.toHaveBeenCalled();
    key(box, { key: "Enter" });
    expect(client.send).toHaveBeenCalledWith("xin chào");
    expect(box.value).toBe("");
  });

  it("does not send blank text", () => {
    const { root, client } = setup();
    key(type(root, "   "), { key: "Enter" });
    expect(client.send).not.toHaveBeenCalled();
  });

  it("shows a counter only near the length limit", () => {
    const { root } = setup();
    type(root, "a");
    expect(q(root, "[data-counter]")?.textContent).toBe("");
    type(root, "a".repeat(7500));
    expect(q(root, "[data-counter]")?.textContent).toContain("7500");
  });

  it("shows a polite live status and a stop button while streaming", () => {
    const { root, client } = setup();
    client.set({ status: "streaming", statusLabel: "Đang tìm…", messages: [user("hi")] });
    expect(q(root, "[data-status]")?.getAttribute("aria-live")).toBe("polite");
    expect(q(root, "[data-status]")?.textContent).toContain("Đang tìm…");
    click(q(root, "[data-action=stop]"));
    expect(client.stop).toHaveBeenCalled();
  });
});

describe("errors", () => {
  it.each([
    ErrorCode.RATE_LIMITED,
    ErrorCode.WIDGET_BUDGET_EXCEEDED,
    ErrorCode.VISITOR_RUN_IN_PROGRESS,
    ErrorCode.INTERNAL_ERROR,
  ])("shows the catalog message for %s in an alert", (code) => {
    const { root, client } = setup();
    client.set({ status: "error", error: new WidgetError(code, "vi", 12) });
    expect(q(root, '[role="alert"]')?.textContent).toContain(errorMessage(code, "vi", 12));
  });
});

describe("identity form", () => {
  const fill = (root: HTMLElement, name: string, email: string) => {
    q<HTMLInputElement>(root, "input[name=name]")!.value = name;
    q<HTMLInputElement>(root, "input[name=email]")!.value = email;
  };
  const submit = (root: HTMLElement) =>
    q<HTMLFormElement>(root, "form[data-identity]")!.dispatchEvent(
      new Event("submit", { cancelable: true }),
    );

  it("validates before saving, then saves trimmed values", async () => {
    const { root, client, services } = setup({ config: { identityForm: "required" } });
    client.set({ requiresIdentity: true });
    expect(q(root, "form[data-identity]")).not.toBeNull();
    fill(root, "", "an@");
    submit(root);
    expect(services.saveIdentity).not.toHaveBeenCalled();
    expect(root.querySelectorAll("[data-field-error]").length).toBe(2);
    expect(q<HTMLInputElement>(root, "input[name=email]")?.getAttribute("aria-invalid")).toBe(
      "true",
    );
    fill(root, " An ", " an@x.vn ");
    submit(root);
    await vi.waitFor(() => expect(q(root, "form[data-identity]")).toBeNull());
    expect(services.saveIdentity).toHaveBeenCalledWith({ name: "An", email: "an@x.vn" });
  });

  it("offers Skip only when the form is optional, once", () => {
    const { root, client } = setup({ config: { identityForm: "optional" } });
    client.set({ requiresIdentity: true });
    click(q(root, "[data-action=skip-identity]"));
    expect(q(root, "form[data-identity]")).toBeNull();
    client.set({ requiresIdentity: true });
    expect(q(root, "form[data-identity]")).toBeNull();
  });

  it("has no Skip when required", () => {
    const { root, client } = setup({ config: { identityForm: "required" } });
    client.set({ requiresIdentity: true });
    expect(q(root, "[data-action=skip-identity]")).toBeNull();
  });
});

describe("menu actions", () => {
  const openMenu = (root: HTMLElement) => click(q(root, "[data-action=menu]"));

  it("confirms before erasing the visitor's conversations", async () => {
    const { root, services } = setup();
    openMenu(root);
    click(q(root, "[data-action=erase]"));
    expect(q(root, '[role="alertdialog"]')).not.toBeNull();
    expect(services.eraseVisitor).not.toHaveBeenCalled();
    click(q(root, "[data-action=erase-confirm]"));
    await vi.waitFor(() => expect(services.eraseVisitor).toHaveBeenCalledTimes(1));
  });

  it("keeps everything when the erase confirm is cancelled", () => {
    const { root, services } = setup();
    openMenu(root);
    click(q(root, "[data-action=erase]"));
    click(q(root, "[data-action=erase-cancel]"));
    expect(q(root, '[role="alertdialog"]')).toBeNull();
    expect(services.eraseVisitor).not.toHaveBeenCalled();
  });

  it("starts a new conversation and closes the frame", () => {
    const { root, client, services } = setup();
    openMenu(root);
    click(q(root, "[data-action=new]"));
    expect(client.reset).toHaveBeenCalled();
    click(q(root, "[data-action=close]"));
    expect(services.close).toHaveBeenCalled();
  });
});

describe("i18n", () => {
  it("prefers the widget's configured locale, then the browser language", () => {
    expect(pickLocale("en", "vi-VN")).toBe("en");
    expect(pickLocale(undefined, "en-US")).toBe("en");
    expect(pickLocale(undefined, "fr")).toBe("vi");
  });
});
