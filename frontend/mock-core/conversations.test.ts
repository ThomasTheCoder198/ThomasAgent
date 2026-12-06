import { describe, expect, it } from "vitest";

import { owner, type Actor } from "./auth.ts";
import { colleague, creatorOf, getConversation, listConversations, writableBy } from "./conversations.ts";
import { DEMO_ORG_ID } from "./orgs.ts";

const admin: Actor = { kind: "platform_admin", user: { ...owner }, memberships: [] };
const member: Actor = {
  kind: "member",
  user: { id: "member-1", email: "m@x.test", displayName: "Mock member" },
  memberships: [{ orgId: DEMO_ORG_ID, permissions: ["chat.use", "conversations.read"] }],
};
const memberWithoutRead: Actor = {
  ...member,
  memberships: [{ orgId: DEMO_ORG_ID, permissions: ["chat.use"] }],
};
const ids = (actor: Actor) => listConversations(DEMO_ORG_ID, { actor }).map((c) => c.id);

describe("mock conversations follow the actor, as core does", () => {
  it("one list scoped by permission: a reader sees the colleague's but never the admin's", () => {
    expect(ids(member)).toEqual(["c-dong-nghiep"]);
  });

  it("a member without conversations.read lists only their own: here nothing, and no refusal", () => {
    expect(ids(memberWithoutRead)).toEqual([]);
    expect(getConversation(DEMO_ORG_ID, "c-dong-nghiep", { actor: memberWithoutRead })).toBeUndefined();
  });

  it("the admin's list is everything, the colleague's included", () => {
    expect(ids(admin)).toContain("c-dong-nghiep");
    expect(ids(admin)).toContain("c-hoan-tien-2026");
  });

  it("hides the admin's conversation from a member by id, and shows the colleague's", () => {
    expect(getConversation(DEMO_ORG_ID, "c-hoan-tien-2026", { actor: member })).toBeUndefined();
    expect(getConversation(DEMO_ORG_ID, "c-dong-nghiep", { actor: member })?.createdBy).toEqual({
      userId: colleague.id,
      displayName: colleague.displayName,
    });
  });

  it("only the creator may write", () => {
    expect(writableBy(DEMO_ORG_ID, "c-dong-nghiep", member)).toBe(false);
    expect(writableBy(DEMO_ORG_ID, "c-dong-nghiep", admin)).toBe(false);
    expect(writableBy(DEMO_ORG_ID, "brand-new", member)).toBe(true);
    expect(creatorOf(member)).toEqual({ userId: "member-1", displayName: "Mock member" });
  });
});
