import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ChatOrgContext } from "@/features/chat/ChatOrgContext";
import { UserMessage } from "@/features/chat/components/AssistantMessage";
import type { ChatMessage } from "@/features/chat/contract";
import messages from "@/messages/en.json";

import type { ChatAttachment } from "../contract";
import { AttachmentPreviewContext, type PreviewTarget } from "../preview";
import type { AttachmentItem } from "../useAttachmentQueue";
import type { ConversationAttachments, SentAttachmentStatus } from "../useConversationAttachments";
import { AttachmentTray } from "./AttachmentTray";

vi.mock("@/components/Orb", () => ({ Orb: () => null }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({}) }));
vi.mock("../api", () => ({
  saveAttachmentToKb: vi.fn(),
  attachmentImageUrl: (t: { orgId: string; conversationId: string }, id: string) =>
    `/api/v1/orgs/${t.orgId}/conversations/${t.conversationId}/attachments/${id}/image`,
}));

const record = (id: string, change: Partial<ChatAttachment> = {}): ChatAttachment => ({
  id,
  conversationId: "c1",
  name: `${id}.png`,
  mediaType: "image/png",
  sizeBytes: 2048,
  status: "ready",
  mode: "image",
  pageCount: null,
  errorCode: null,
  createdAt: "2026-11-22T00:00:00Z",
  expiresAt: "2026-12-22T00:00:00Z",
  ...change,
});

const known = (statuses: Record<string, SentAttachmentStatus>): ConversationAttachments => ({
  statusOf: (id) => statuses[id] ?? "expired",
  remember: vi.fn(),
  count: 0,
});

const message = (...files: [id: string, name: string][]): ChatMessage => ({
  id: "u1",
  role: "user",
  parts: files.map(([id, filename]) => ({
    type: "file" as const,
    mediaType: "image/png",
    filename,
    url: `attachment:${id}`,
  })),
});

function sent(files: ConversationAttachments, ui: ChatMessage, open = vi.fn()) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ChatOrgContext value="o1">
        <AttachmentPreviewContext value={open}>
          <UserMessage message={ui} attachments={files} />
        </AttachmentPreviewContext>
      </ChatOrgContext>
    </NextIntlClientProvider>,
  );
  return open;
}

const draft = (file: File, change: Partial<AttachmentItem> = {}): AttachmentItem => ({
  key: file.name,
  file,
  state: "ready",
  loaded: file.size,
  ...change,
});

function tray(items: AttachmentItem[], open = vi.fn()) {
  const ui = (list: AttachmentItem[]) => (
    <NextIntlClientProvider locale="en" messages={messages}>
      <AttachmentPreviewContext value={open}>
        <AttachmentTray items={list} event={undefined} onRemove={vi.fn()} onRetry={vi.fn()} />
      </AttachmentPreviewContext>
    </NextIntlClientProvider>
  );
  const view = render(ui(items));
  return { open, rerender: (list: AttachmentItem[]) => view.rerender(ui(list)), unmount: view.unmount };
}

const createObjectURL = vi.fn();
const revokeObjectURL = vi.fn();
beforeEach(() => {
  createObjectURL.mockReset().mockReturnValue("blob:thumb-1");
  revokeObjectURL.mockReset();
  Object.assign(URL, { createObjectURL, revokeObjectURL });
});
afterEach(() => vi.restoreAllMocks());

describe("sent image chips", () => {
  it("a ready image takes its thumbnail from the core image route, lazily, named by its file", () => {
    sent(known({ a1: record("a1") }), message(["a1", "shot.png"]));
    const img = screen.getByRole("img", { name: "shot.png" });
    expect(img).toHaveAttribute("src", "/api/v1/orgs/o1/conversations/c1/attachments/a1/image");
    expect(img).toHaveAttribute("loading", "lazy");
    expect(img).toHaveAttribute("decoding", "async");
  });

  it("shows the type icon until the picture has loaded, then only the picture", () => {
    sent(known({ a1: record("a1") }), message(["a1", "shot.png"]));
    const img = screen.getByRole("img", { name: "shot.png" });
    expect(img).toHaveClass("opacity-0");
    fireEvent.load(img);
    expect(img).not.toHaveClass("opacity-0");
  });

  it("falls back to the icon without a word when the picture cannot be loaded", () => {
    sent(known({ a1: record("a1") }), message(["a1", "shot.png"]));
    fireEvent.error(screen.getByRole("img", { name: "shot.png" }));
    expect(screen.queryByRole("img", { name: "shot.png" })).toBeNull();
    expect(screen.getByRole("button", { name: "shot.png, options" })).toBeInTheDocument();
  });

  it("an expired image never asks for the picture", () => {
    sent(known({}), message(["a1", "shot.png"]));
    expect(document.querySelector("img")).toBeNull();
  });

  it("a non-image file has no thumbnail", () => {
    sent(
      known({ a1: record("a1", { name: "c.pdf", mediaType: "application/pdf", mode: "inline" }) }),
      message(["a1", "c.pdf"]),
    );
    expect(document.querySelector("img")).toBeNull();
  });

  it("the menu's View opens the panel on that attachment, for any ready type", async () => {
    const pdf = record("a2", { name: "c.pdf", mediaType: "application/pdf", mode: "inline", pageCount: 3 });
    const open = sent(known({ a1: record("a1"), a2: pdf }), message(["a1", "shot.png"], ["a2", "c.pdf"]));
    await userEvent.click(screen.getByRole("button", { name: "c.pdf, options" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "View" }));
    expect(open).toHaveBeenCalledTimes(1);
    const target = open.mock.calls[0]?.[0] as PreviewTarget;
    expect(target).toMatchObject({
      source: "sent",
      id: "a2",
      conversationId: "c1",
      name: "c.pdf",
      pageCount: 3,
    });
  });
});

describe("draft chips", () => {
  const png = new File(["x"], "shot.png", { type: "image/png" });

  it("shows the local file as the thumbnail, with no network and a revoked URL on removal", () => {
    const view = tray([draft(png)]);
    expect(createObjectURL).toHaveBeenCalledWith(png);
    expect(screen.getByRole("img", { name: "shot.png" })).toHaveAttribute("src", "blob:thumb-1");
    view.unmount();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:thumb-1");
  });

  it("revokes the URL when the chip leaves the tray", () => {
    const view = tray([draft(png)]);
    view.rerender([]);
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:thumb-1");
  });

  it("opens the panel on a local picture or text file, and not on a pdf", async () => {
    const txt = new File(["hi"], "n.txt", { type: "text/plain" });
    const pdf = new File(["%PDF"], "c.pdf", { type: "application/pdf" });
    const { open } = tray([draft(png), draft(txt), draft(pdf)]);
    await userEvent.click(screen.getByRole("button", { name: "View shot.png" }));
    await userEvent.click(screen.getByRole("button", { name: "View n.txt" }));
    expect(screen.queryByRole("button", { name: "View c.pdf" })).toBeNull();
    expect(open.mock.calls.map((c) => (c[0] as PreviewTarget).source)).toEqual(["local", "local"]);
    expect((open.mock.calls[0]?.[0] as { file: File }).file).toBe(png);
  });

  it("keeps Delete removing a focused chip while the preview button exists", async () => {
    const onRemove = vi.fn();
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <AttachmentTray items={[draft(png)]} event={undefined} onRemove={onRemove} onRetry={vi.fn()} />
      </NextIntlClientProvider>,
    );
    screen.getByRole("listitem", { name: "shot.png" }).focus();
    await userEvent.keyboard("{Delete}");
    expect(onRemove).toHaveBeenCalledWith("shot.png");
  });
});
