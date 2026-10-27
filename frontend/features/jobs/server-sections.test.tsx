import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import type { Loaded } from "@/lib/api/loaded";
import { ErrorCode } from "@/lib/errors/codes.gen";

const mocks = vi.hoisted(() => ({
  jobsLinkProps: vi.fn(),
  ingestProps: vi.fn(),
  getTranslations: vi.fn(async () => (key: string) => key),
}));

vi.mock("server-only", () => ({}));
vi.mock("next-intl/server", () => ({ getTranslations: mocks.getTranslations }));
vi.mock("./JobsLinkSection", () => ({
  JobsLinkSection: (props: unknown) => {
    mocks.jobsLinkProps(props);
    return null;
  },
}));
vi.mock("./IngestHealth", () => ({
  IngestHealth: (props: unknown) => {
    mocks.ingestProps(props);
    return null;
  },
}));

import { safeSectionRead } from "./server-sections";

describe("streamed jobs server sections", () => {
  beforeEach(() => vi.clearAllMocks());

  it("turns a rejected Jobs read into a section failure and preserves catalog request details", async () => {
    const rejected = new ApiError(
      ErrorCode.INTERNAL_ERROR,
      "Service unavailable",
      503,
      undefined,
      "req-jobs",
    );
    const result = await safeSectionRead(Promise.reject(rejected) as Promise<Loaded<never>>);

    expect(result).toEqual({
      ok: false,
      message: "Service unavailable",
      requestId: "req-jobs",
    });
  });

  it("turns unexpected read rejections into localized generic section errors", async () => {
    const result = await safeSectionRead(
      Promise.reject(new Error("private transport detail")) as Promise<Loaded<never>>,
    );

    expect(result).toEqual({ ok: false, message: "generic" });
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.message).not.toContain("private transport detail");
  });
});
