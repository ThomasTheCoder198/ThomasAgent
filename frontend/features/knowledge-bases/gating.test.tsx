import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import type { KbFile, KnowledgeBase } from "@/lib/ragx/types";
import { AsAdmin, AsMember, presetSet } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { FileRow } from "./components/FileRow";
import { KnowledgeBaseHeader } from "./components/KnowledgeBaseHeader";

vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }) }));

const kb = {
  id: "kb1",
  name: "Policies",
  isDefault: false,
  embeddingModel: "m",
  embeddingDims: 3,
  describeImages: false,
  fileCount: 1,
  createdAt: "2026-10-10T00:00:00Z",
  updatedAt: "2026-10-10T00:00:00Z",
} as KnowledgeBase;
const failedFile = {
  id: "f1",
  name: "a.pdf",
  version: 1,
  status: "failed",
  sizeBytes: 10,
  updatedAt: "2026-10-10T00:00:00Z",
} as KbFile;

const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);
const as = (codes: readonly string[], children: React.ReactNode) =>
  render(intl(<AsMember codes={codes}>{children}</AsMember>));
const header = <KnowledgeBaseHeader orgId="o1" knowledgeBase={kb} />;
const row = <FileRow orgId="o1" kbId="kb1" file={failedFile} onChange={vi.fn()} onRemove={vi.fn()} />;

describe("KB controls follow the knowledge_bases codes", () => {
  it("gives a reader no rename and no delete on the KB header", () => {
    as(["knowledge_bases.read"], header);
    expect(screen.queryByRole("button", { name: messages.kb.rename })).toBeNull();
    expect(screen.queryByRole("button", { name: messages.kb.delete })).toBeNull();
  });

  it("gives content_editor rename and delete (it holds update and delete)", () => {
    as(presetSet("content_editor"), header);
    expect(screen.getByRole("button", { name: messages.kb.rename })).toBeVisible();
    expect(screen.getByRole("button", { name: messages.kb.delete })).toBeVisible();
  });

  it("splits update from delete: update alone renames but cannot delete", () => {
    as(["knowledge_bases.update"], header);
    expect(screen.getByRole("button", { name: messages.kb.rename })).toBeVisible();
    expect(screen.queryByRole("button", { name: messages.kb.delete })).toBeNull();
  });

  it("gives a reader a file row with download only: no retry and no delete", () => {
    as(["knowledge_bases.read"], row);
    expect(screen.getAllByRole("button", { name: messages.kb.download }).length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: messages.kb.retry })).toBeNull();
    expect(screen.queryByRole("button", { name: messages.kb.delete })).toBeNull();
  });

  it("keeps retry and delete on a file row for the platform admin", () => {
    render(intl(<AsAdmin>{row}</AsAdmin>));
    expect(screen.getByRole("button", { name: messages.kb.retry })).toBeVisible();
    expect(screen.getByRole("button", { name: messages.kb.delete })).toBeVisible();
  });
});
