import type { IncomingMessage, ServerResponse } from "node:http";
import { describe, expect, it } from "vitest";

import { DEMO_ORG_ID } from "./orgs.ts";
import { authorize } from "./permissions.ts";
import { me } from "./auth.ts";

const BETA = "3f2b7c1e-5a4d-4b8e-9c10-6d2f8a1b0e02";

function call(
  handler: (req: IncomingMessage, res: ServerResponse) => unknown,
  method: string,
  url: string,
  as?: string,
) {
  const req = {
    method,
    url,
    headers: { cookie: as ? `thomas_mock_as=${as}` : "" },
  } as unknown as IncomingMessage;
  const out = { status: 0, body: "" };
  const res = {
    writeHead: (status: number) => {
      out.status = status;
    },
    end: (body?: string) => {
      out.body = body ?? "";
    },
  } as unknown as ServerResponse;
  const passed = handler(req, res);
  return { passed, ...out };
}
const allowed = (method: string, url: string, as?: string) => call(authorize, method, url, as);

describe("mock-core authorize", () => {
  it("lets the admin do anything", () => {
    expect(allowed("GET", "/api/v1/providers").passed).toBe(true);
    expect(allowed("POST", `/api/v1/orgs/${BETA}/agents`).passed).toBe(true);
  });

  it("allows a member the routes their preset grants", () => {
    const as = "member:chat_only";
    expect(allowed("GET", `/api/v1/orgs/${DEMO_ORG_ID}/agents`, as).passed).toBe(true);
    expect(allowed("POST", `/api/v1/orgs/${DEMO_ORG_ID}/chat`, as).passed).toBe(true);
    expect(allowed("GET", "/api/v1/orgs", as).passed).toBe(true);
  });

  it("refuses a missing permission with FORBIDDEN, a platform route too", () => {
    const as = "member:chat_only";
    const create = allowed("POST", `/api/v1/orgs/${DEMO_ORG_ID}/agents`, as);
    expect([create.passed, create.status]).toEqual([false, 403]);
    expect(create.body).toContain("FORBIDDEN");
    expect(allowed("GET", "/api/v1/providers", as).status).toBe(403);
    expect(allowed("GET", `/api/v1/orgs/${DEMO_ORG_ID}/members`, as).status).toBe(403);
    expect(allowed("GET", `/api/v1/orgs/${DEMO_ORG_ID}/members`, "member:org_admin").passed).toBe(true);
  });

  it("answers NOT_FOUND for an org the member is not in", () => {
    const refused = allowed("GET", `/api/v1/orgs/${BETA}/agents`, "member:org_admin");
    expect([refused.passed, refused.status]).toEqual([false, 404]);
  });

  it("serves /auth/me by kind", () => {
    expect(JSON.parse(call(me, "GET", "/api/v1/auth/me").body).data.kind).toBe("platform_admin");
    const member = JSON.parse(call(me, "GET", "/api/v1/auth/me", "member:chat_only").body).data;
    expect(member.kind).toBe("member");
    expect(member.memberships).toEqual([
      { orgId: DEMO_ORG_ID, permissions: ["agents.read", "chat.use", "conversations.read"] },
    ]);
  });
});
