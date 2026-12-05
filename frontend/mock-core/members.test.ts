import { execFileSync } from "node:child_process";
import type { IncomingMessage, ServerResponse } from "node:http";
import { Readable } from "node:stream";
import { describe, expect, it } from "vitest";

import {
  inviteMember,
  listMembers,
  patchMember,
  removeMember,
  resendMember,
  resetMembers,
} from "./members.ts";
import { DEMO_ORG_ID } from "./orgs.ts";

function call(
  handler: (req: IncomingMessage, res: ServerResponse) => unknown,
  method: string,
  body?: unknown,
  as?: string,
) {
  const req = Object.assign(Readable.from(body === undefined ? [] : [Buffer.from(JSON.stringify(body))]), {
    method,
    url: "/",
    headers: { cookie: as ? `thomas_mock_as=${as}` : "" },
  }) as unknown as IncomingMessage;
  const out = { status: 0, body: "" };
  const res = {
    writeHead: (status: number) => {
      out.status = status;
    },
    end: (text?: string) => {
      out.body = text ?? "";
    },
  } as unknown as ServerResponse;
  return Promise.resolve(handler(req, res)).then(() => out);
}

describe("mock-core members", () => {
  it("invites with normalized permissions, then lists, patches and removes", async () => {
    resetMembers();
    const created = await call((q, r) => inviteMember(q, r, DEMO_ORG_ID), "POST", {
      email: " New@Example.com ",
      permissions: ["agents.update"],
    });
    expect(created.status).toBe(201);
    const member = JSON.parse(created.body).data;
    expect(member.email).toBe("new@example.com");
    expect(member.permissions).toEqual([
      "agents.read",
      "agents.update",
      "knowledge_bases.read",
      "tools.read",
    ]);

    const dup = await call((q, r) => inviteMember(q, r, DEMO_ORG_ID), "POST", {
      email: "new@example.com",
      permissions: [],
    });
    expect(JSON.parse(dup.body).error.code).toBe("MEMBER_ALREADY_EXISTS");

    const patched = await call((q, r) => patchMember(q, r, DEMO_ORG_ID, member.id), "PATCH", {
      permissions: ["chat.use"],
    });
    expect(JSON.parse(patched.body).data.permissions).toEqual(["agents.read", "chat.use"]);

    expect((await call((q, r) => removeMember(q, r, DEMO_ORG_ID, member.id), "DELETE")).status).toBe(204);
    const gone = await call((q, r) => removeMember(q, r, DEMO_ORG_ID, member.id), "DELETE");
    expect(JSON.parse(gone.body).error.code).toBe("MEMBER_NOT_FOUND");
  });

  it("validates the email and permission codes, and stops a member granting what they lack", async () => {
    resetMembers();
    const bad = await call((q, r) => inviteMember(q, r, DEMO_ORG_ID), "POST", {
      email: "nope",
      permissions: [],
    });
    expect(JSON.parse(bad.body).error.details.fields[0].field).toBe("email");
    const unknown = await call((q, r) => inviteMember(q, r, DEMO_ORG_ID), "POST", {
      email: "a@b.co",
      permissions: ["x.y"],
    });
    expect(JSON.parse(unknown.body).error.details.fields[0].field).toBe("permissions");
    const over = await call(
      (q, r) => inviteMember(q, r, DEMO_ORG_ID),
      "POST",
      { email: "a@b.co", permissions: ["members.delete"] },
      "member:content_editor",
    );
    expect(JSON.parse(over.body).error.code).toBe("FORBIDDEN");
  });

  it("lists the seeded members", async () => {
    resetMembers();
    const listed = await call((q, r) => listMembers(q, r, DEMO_ORG_ID), "GET");
    expect(
      JSON.parse(listed.body)
        .data.map((m: { status: string }) => m.status)
        .sort(),
    ).toEqual(["active", "expired", "invited", "invited"]);
  });

  it("resends only to a pending or expired invitation and keeps an invite with no mail as not_configured", async () => {
    resetMembers();
    const rows = JSON.parse((await call((q, r) => listMembers(q, r, DEMO_ORG_ID), "GET")).body).data;
    const byEmail = (email: string) => rows.find((m: { email: string }) => m.email === email);
    expect(byEmail("copy@example.com").emailStatus).toBe("not_configured");
    const active = await call(
      (q, r) => resendMember(q, r, DEMO_ORG_ID, byEmail("an@example.com").id),
      "POST",
    );
    expect(JSON.parse(active.body).error.code).toBe("MEMBER_ALREADY_EXISTS");
    const expired = await call(
      (q, r) => resendMember(q, r, DEMO_ORG_ID, byEmail("old@example.com").id),
      "POST",
    );
    expect(JSON.parse(expired.body).data.status).toBe("invited");
  });

  it("refuses a member editing or removing a holder of permissions they lack (5.4)", async () => {
    resetMembers();
    const rows = JSON.parse((await call((q, r) => listMembers(q, r, DEMO_ORG_ID), "GET")).body).data;
    const stronger = rows.find((m: { email: string }) => m.email === "binh@example.com");
    // binh holds agents.update (and the codes it implies); a chat_only member holds none of those.
    const patched = await call(
      (q, r) => patchMember(q, r, DEMO_ORG_ID, stronger.id),
      "PATCH",
      { permissions: ["chat.use"] },
      "member:chat_only",
    );
    expect(JSON.parse(patched.body).error.code).toBe("FORBIDDEN");
    const removed = await call(
      (q, r) => removeMember(q, r, DEMO_ORG_ID, stronger.id),
      "DELETE",
      undefined,
      "member:chat_only",
    );
    expect(JSON.parse(removed.body).error.code).toBe("FORBIDDEN");
  });

  it("loads under Node's strip-only TypeScript mode, the way `npm run mock-core` runs it", () => {
    // Vitest transpiles everything, so only a real Node process catches enums or parameter properties.
    const code = 'await import("./mock-core/members.ts"); await import("./mock-core/permissions.ts");';
    expect(() =>
      execFileSync(process.execPath, ["--input-type=module", "-e", code], { stdio: "pipe" }),
    ).not.toThrow();
  });
});
