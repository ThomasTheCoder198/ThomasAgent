import { describe, expect, it } from "vitest";

import { normalize } from "@/lib/permissions/set";

import type { Member } from "./contract";
import { actionsFor } from "./row-actions";

const member = (over: Partial<Member>): Member => ({
  id: "m1",
  email: "a@example.com",
  displayName: "",
  permissions: normalize(["chat.use"]),
  status: "active",
  invitedBy: "u0",
  invitedAt: "2026-12-01T00:00:00Z",
  inviteExpiresAt: "2026-12-15T00:00:00Z",
  joinedAt: null,
  emailStatus: "sent",
  emailSentAt: null,
  ...over,
});

const all = { update: true, create: true, delete: true };
const admin = { held: null, selfEmail: null, caps: all };

describe("actionsFor", () => {
  it("gives the admin every action that fits the row", () => {
    expect(actionsFor(member({}), admin)).toEqual(["edit", "remove"]);
    expect(actionsFor(member({ status: "invited" }), admin)).toEqual(["edit", "resend", "remove"]);
    expect(actionsFor(member({ status: "expired" }), admin)).toEqual(["edit", "resend", "remove"]);
  });

  it("offers the login link only for an unexpired invitation with no mail set up", () => {
    const invited = { status: "invited", emailStatus: "not_configured" } as const;
    expect(actionsFor(member(invited), admin)).toContain("copyLink");
    expect(actionsFor(member({ ...invited, status: "expired" }), admin)).not.toContain("copyLink");
    expect(actionsFor(member({ status: "invited", emailStatus: "sent" }), admin)).not.toContain("copyLink");
  });

  it("gives a member's own row no actions, whatever the letter case", () => {
    const ctx = { ...admin, held: new Set(normalize(["members.update"])), selfEmail: " A@Example.com " };
    expect(actionsFor(member({}), ctx)).toEqual([]);
  });

  it("gives a stronger holder's row no actions", () => {
    const held = new Set(normalize(["members.update", "chat.use"]));
    const ctx = { held, selfEmail: "me@example.com", caps: all };
    expect(actionsFor(member({ permissions: normalize(["chat.use"]) }), ctx)).toEqual(["edit", "remove"]);
    expect(actionsFor(member({ permissions: normalize(["tools.update"]) }), ctx)).toEqual([]);
  });

  it("follows the caps: no update, no edit", () => {
    const caps = { update: false, create: false, delete: true };
    expect(actionsFor(member({ status: "invited" }), { ...admin, caps })).toEqual(["remove"]);
  });
});
