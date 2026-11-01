import { afterEach, describe, expect, it, vi } from "vitest";
import { uploadApp, updateTool, activateVersion, deleteApp, setAgentSources } from "./api";
const calls: Array<{ url: string; method: string; body?: string }> = [];
function core(status: number, body: unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit) => {
      calls.push({ url, method: init.method ?? "GET", body: init.body as string });
      return new Response(status === 204 ? null : JSON.stringify(body), { status });
    }),
  );
}
afterEach(() => {
  vi.unstubAllGlobals();
  calls.length = 0;
});
describe("tools api", () => {
  it("uploads a manifest under the org and returns the detail", async () => {
    core(201, { data: { app: { id: "app1" }, versions: [], tools: [] } });
    expect((await uploadApp("o1", { manifest: "schemaVersion: 1", activate: true }, "vi")).app.id).toBe(
      "app1",
    );
    expect(calls[0]).toMatchObject({ url: "/api/v1/orgs/o1/apps", method: "POST" });
    expect(JSON.parse(calls[0]!.body!)).toEqual({ manifest: "schemaVersion: 1", activate: true });
  });
  it("patches only the fields given", async () => {
    core(200, { data: { id: "t1", policy: "off" } });
    await updateTool("o1", "t1", { policy: "off" }, "vi");
    expect(calls[0]).toMatchObject({ url: "/api/v1/orgs/o1/tools/t1", method: "PATCH" });
    expect(JSON.parse(calls[0]!.body!)).toEqual({ policy: "off" });
  });
  it("raises an ApiError with field details on 400", async () => {
    core(400, {
      error: {
        code: "VALIDATION_FAILED",
        message: "x",
        requestId: "req_12345678",
        details: { fields: [{ field: "tools/0/timeoutMs", code: "INVALID" }] },
      },
    });
    await expect(uploadApp("o1", { manifest: "x", activate: false }, "vi")).rejects.toMatchObject({
      code: "VALIDATION_FAILED",
      requestId: "req_12345678",
      details: { fields: [{ field: "tools/0/timeoutMs", code: "INVALID" }] },
    });
  });
  it("activates a version and deletes an app", async () => {
    core(200, { data: { app: { id: "app1" }, versions: [], tools: [] } });
    await activateVersion("o1", "app1", "v2", "vi");
    expect(calls[0]).toMatchObject({ url: "/api/v1/orgs/o1/apps/app1/versions/v2/activate", method: "POST" });
    core(204, null);
    await deleteApp("o1", "app1", "vi");
    expect(calls[1]).toMatchObject({ url: "/api/v1/orgs/o1/apps/app1", method: "DELETE" });
  });
  it("replaces agent sources and escapes path identifiers", async () => {
    core(200, { data: { sourceIds: ["s1"], toolCount: 5, maxTools: 40 } });
    await setAgentSources("o/1", "a1", ["s1"], "en");
    expect(calls[0]).toMatchObject({ url: "/api/v1/orgs/o%2F1/agents/a1/tool-sources", method: "PUT" });
    expect(JSON.parse(calls[0]!.body!)).toEqual({ sourceIds: ["s1"] });
  });
});
