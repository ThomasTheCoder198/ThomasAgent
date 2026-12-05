import { describe, expect, it } from "vitest";

import { PRESETS, type PermissionCode } from "@/lib/permissions/catalog.gen";
import { normalize } from "@/lib/permissions/set";

import {
  isWithin,
  lockOf,
  presetAllowed,
  presetFor,
  presetSet,
  shown,
  toPermissions,
  toggle,
  type Chosen,
} from "./matrix";

const chosen = (...codes: PermissionCode[]): Chosen => new Set(codes);

describe("matrix logic", () => {
  it("ticking a non-read action shows the read and the requires, and locks them", () => {
    const next = toggle(chosen(), "agents.update", true, null);
    expect([...shown(next)].sort()).toEqual(
      ["agents.read", "agents.update", "knowledge_bases.read", "tools.read"].sort(),
    );
    expect(lockOf("agents.read", next, null)).toEqual({ kind: "required", by: "agents.update" });
    expect(lockOf("tools.read", next, null)).toEqual({ kind: "required", by: "agents.update" });
    expect(lockOf("agents.update", next, null)).toBeNull();
    // A locked cell ignores a click: the set is returned as is.
    expect(toggle(next, "agents.read", false, null)).toBe(next);
  });

  it("unticking the action frees what it required", () => {
    const on = toggle(chosen(), "agents.update", true, null);
    const off = toggle(on, "agents.update", false, null);
    expect([...shown(off)]).toEqual([]);
  });

  it("locks agents.read while chat.use needs it (an explicit requires)", () => {
    const next = toggle(chosen(), "chat.use", true, null);
    expect(lockOf("agents.read", next, null)).toEqual({ kind: "required", by: "chat.use" });
  });

  it("each preset fills exactly its codes", () => {
    for (const preset of PRESETS) {
      const set = presetSet(preset);
      expect([...set].sort()).toEqual(normalize(preset.permissions));
      expect(presetFor([...shown(set)])?.key).toBe(preset.key);
    }
    expect(presetFor(["chat.use"])).toBeNull();
  });

  it("a delegated actor cannot tick a code outside their own set", () => {
    const held = new Set(normalize(["members.update", "chat.use"]));
    expect(lockOf("tools.create", chosen(), held)).toEqual({ kind: "notHeld" });
    const same = chosen();
    expect(toggle(same, "tools.create", true, held)).toBe(same);
    expect(toggle(chosen(), "chat.use", true, held)).toEqual(new Set(["chat.use"]));
  });

  it("a preset that is not a subset of the actor's set is not allowed", () => {
    const held = new Set(normalize(["chat.use", "conversations.read"]));
    const byKey = Object.fromEntries(PRESETS.map((p) => [p.key, presetAllowed(p, held)]));
    expect(byKey).toEqual({ chat_only: true, content_editor: false, org_admin: false });
    expect(PRESETS.every((p) => presetAllowed(p, null))).toBe(true);
  });

  it("sends the normalized, sorted set", () => {
    expect(toPermissions(chosen("agents.update"))).toEqual(normalize(["agents.update"]));
  });

  it("a set that is not a subset belongs to someone stronger", () => {
    const held = new Set(normalize(["members.update"]));
    expect(isWithin(["members.read"], held)).toBe(true);
    expect(isWithin(["members.read", "tools.read"], held)).toBe(false);
    expect(isWithin(["tools.read"], null)).toBe(true);
  });
});
