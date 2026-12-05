import { describe, expect, it } from "vitest";

import { ADMIN_ACCESS } from "./access";
import { canSeeNav, type NavKey } from "./nav";
import { presetSet } from "./testing";

const KEYS: NavKey[] = ["agents", "knowledgeBases", "tools", "usage", "settings"];
const visible = (access: Parameters<typeof canSeeNav>[0]) => KEYS.filter((key) => canSeeNav(access, key));
const member = (permissions: string[]) => ({ isPlatformAdmin: false, permissions });

describe("nav items per preset", () => {
  it("shows the platform admin every item", () => {
    expect(visible(ADMIN_ACCESS)).toEqual(KEYS);
  });

  it("chat_only sees Agents only: it reads agents but no KB, tools, usage or members", () => {
    expect(visible(member(presetSet("chat_only")))).toEqual(["agents"]);
  });

  it("content_editor sees Agents, KB, Tools and Usage, and no Settings (no members.read)", () => {
    expect(visible(member(presetSet("content_editor")))).toEqual([
      "agents",
      "knowledgeBases",
      "tools",
      "usage",
    ]);
  });

  it("org_admin sees every item, Settings through members.read", () => {
    expect(visible(member(presetSet("org_admin")))).toEqual(KEYS);
  });

  it("shows nothing to a member with no permissions", () => {
    expect(visible(member([]))).toEqual([]);
  });
});
