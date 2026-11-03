// @vitest-environment node
import type { IncomingMessage, ServerResponse } from "node:http";
import { expect, it, vi } from "vitest";
import { composioRoute, resetComposio } from "./composio";

it("flips org accounts from pending to active after a simulated connection, without changing another org", () => {
  const accounts = (org: string) => {
    const end = vi.fn();
    composioRoute(
      { method: "GET", headers: {} } as IncomingMessage,
      { writeHead: vi.fn(), end } as unknown as ServerResponse,
      org,
      "accounts",
    );
    return JSON.parse(end.mock.calls[0]![0]).data;
  };
  resetComposio("connect-a", "pending");
  resetComposio("connect-b", "pending");
  expect(accounts("connect-a")).toMatchObject([{ toolkit: "github", status: "INITIATED" }]);
  resetComposio("connect-a", "active");
  expect(accounts("connect-a")).toMatchObject([{ toolkit: "github", status: "ACTIVE" }]);
  expect(accounts("connect-b")).toMatchObject([{ toolkit: "github", status: "INITIATED" }]);
  resetComposio("connect-a");
  resetComposio("connect-b");
});
