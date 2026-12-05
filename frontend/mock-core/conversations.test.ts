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
const ids = (actor: Actor, listOwner: "me" | "all") =>
  listConversations(DEMO_ORG_ID, { actor, owner: listOwner }).map((c) => c.id);

describe("mock conversations follow the actor, as core does", () => {
  it("a member's own list is only theirs; `all` adds the colleague's but never the admin's", () => {
    expect(ids(member, "me")).toEqual([]);
    expect(ids(member, "all")).toEqual(["c-dong-nghiep"]);
  });

  it("the admin's list: own by default, everything with `all`", () => {
    expect(ids(admin, "me")).not.toContain("c-dong-nghiep");
    expect(ids(admin, "all")).toContain("c-dong-nghiep");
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
