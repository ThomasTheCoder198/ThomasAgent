import { afterEach, describe, expect, it, vi } from "vitest";
import { createSession } from "../src/frame/client/session";
import type { Session } from "../src/frame/client/session";

const created: Session[] = [];
const reply = (credential?: string) =>
  new Response(
    JSON.stringify({
      data: {
        visitorId: "vis_1",
        credential,
        token: "token",
        expiresAt: new Date(Date.now() + 900000).toISOString(),
        requiresIdentity: false,
      },
    }),
  );
const sent = (fetcher: ReturnType<typeof vi.fn<typeof fetch>>) =>
  fetcher.mock.calls.map(([, init]) => JSON.parse(String(init?.body)) as Record<string, unknown>);
function make(fetcher: typeof fetch, newPageSessionId?: () => string) {
  const session = createSession({
    key: "wk_test",
    parentOrigin: "https://parent.example",
    fetch: fetcher,
    newPageSessionId,
  });
  created.push(session);
  return session;
}
afterEach(() => {
  for (const session of created.splice(0)) session.dispose();
  localStorage.clear();
});

describe("page session id", () => {
  it("is sent on every issue of one session, token refreshes included", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockImplementation(() => Promise.resolve(reply("secret")));
    const session = make(fetcher);
    await session.get();
    await session.get(true);
    const bodies = sent(fetcher);
    expect(bodies).toHaveLength(2);
    expect(bodies[0]?.pageSessionId).toMatch(/^[0-9a-f-]{36}$/);
    expect(bodies[1]?.pageSessionId).toBe(bodies[0]?.pageSessionId);
  });

  it("is new for every createSession, like a page load, while the visitor is kept", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockImplementation(() => Promise.resolve(reply("secret")));
    await make(fetcher).get();
    await make(fetcher).get();
    const [first, second] = sent(fetcher);
    expect(first?.pageSessionId).not.toBe(second?.pageSessionId);
    expect(second).toMatchObject({ visitorId: "vis_1", credential: "secret" });
  });

  it("is kept in memory only", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockImplementation(() => Promise.resolve(reply("secret")));
    await make(fetcher, () => "page-1").get();
    expect(JSON.stringify({ ...localStorage })).not.toContain("page-1");
  });

  it("survives the retry that drops a rejected credential", async () => {
    localStorage.setItem(
      "thomas-widget:wk_test",
      JSON.stringify({ visitorId: "vis_old", credential: "stale" }),
    );
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: { code: "VISITOR_TOKEN_INVALID" } }), { status: 401 }),
      )
      .mockResolvedValueOnce(reply("fresh"));
    await make(fetcher, () => "page-1").get();
    const [rejected, retried] = sent(fetcher);
    expect(rejected).toMatchObject({ pageSessionId: "page-1", visitorId: "vis_old" });
    expect(retried).toMatchObject({ pageSessionId: "page-1" });
    expect(retried).not.toHaveProperty("visitorId");
  });
});
