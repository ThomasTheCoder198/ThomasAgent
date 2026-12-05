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
    expect(serverFetch).toHaveBeenCalledWith("/api/v1/auth/providers");
  });

  it("reports no Google when core says so", async () => {
    serverFetch.mockResolvedValue({ google: false });
    expect(await getAuthProviders()).toEqual({ google: false });
  });

  it("hides Google instead of failing when the request fails", async () => {
    serverFetch.mockRejectedValue(new Error("core down"));
    expect(await getAuthProviders()).toEqual({ google: false });
  });
});
