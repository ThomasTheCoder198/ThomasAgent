import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));
const serverFetch = vi.fn();
vi.mock("@/lib/api/server", () => ({ serverFetch: (...args: unknown[]) => serverFetch(...args) }));

import { getAuthProviders } from "./providers";

afterEach(() => serverFetch.mockReset());

describe("getAuthProviders", () => {
  it("reports Google when core has it configured", async () => {
    serverFetch.mockResolvedValue({ google: true });
    expect(await getAuthProviders()).toEqual({ google: true });
    expect(serverFetch).toHaveBeenCalledWith("/api/v1/auth/providers", {
      signal: expect.any(AbortSignal),
    });
  });

  it("reports no Google when core says so", async () => {
    serverFetch.mockResolvedValue({ google: false });
    expect(await getAuthProviders()).toEqual({ google: false });
  });

  it("hides Google instead of failing when the request fails", async () => {
    serverFetch.mockRejectedValue(new Error("core down"));
    expect(await getAuthProviders()).toEqual({ google: false });
  });

  it("hides Google when core accepts the connection but does not answer in time", async () => {
    const deadline = new AbortController();
    const timeout = vi.spyOn(AbortSignal, "timeout").mockReturnValue(deadline.signal);
    serverFetch.mockImplementation(
      (_path: string, init?: RequestInit) =>
        new Promise((_resolve, reject) =>
          init?.signal?.addEventListener("abort", () => reject(new Error("timed out"))),
        ),
    );
    const providers = getAuthProviders();
    deadline.abort();
    expect(await providers).toEqual({ google: false });
    expect(timeout).toHaveBeenCalledWith(3000);
    timeout.mockRestore();
  });
});
