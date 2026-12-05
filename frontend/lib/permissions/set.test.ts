// @vitest-environment node
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

import {
  APP_PROXY_GROUPS,
  PERMISSION_CODES,
  PERMISSION_GROUPS,
  PRESETS,
  REQUIRES,
  type PermissionCode,
} from "./catalog.gen";
import { can, normalize, UnknownPermissionError } from "./set";

type CatalogJson = {
  groups: { key: string; actions: string[] }[];
  requires: Record<string, string[]>;
  presets: { key: string; permissions: string[] }[];
  appProxy: { prefix: string; group: string }[];
};

const json = JSON.parse(
  readFileSync(fileURLToPath(new URL("../../../contracts/permissions.json", import.meta.url)), "utf8"),
) as CatalogJson;

describe("normalize", () => {
  it("adds the implied read and the explicit requires", () => {
    const set = normalize(["agents.update"]);
    expect(set).toEqual(
      expect.arrayContaining(["agents.update", "agents.read", "knowledge_bases.read", "tools.read"]),
    );
    expect(set).not.toContain("agents.create");
  });

  it("follows requires transitively", () => {
    expect(normalize(["chat.use"])).toEqual(["agents.read", "chat.use"]);
  });

  it("sorts, dedupes and accepts an empty list", () => {
    expect(normalize(["usage.read", "usage.read"])).toEqual(["usage.read"]);
    expect(normalize([])).toEqual([]);
  });

  it("rejects unknown codes", () => {
    for (const bad of ["agents.fly", "ghost.read", "", "chat.read"]) {
      expect(() => normalize(["agents.read", bad])).toThrow(UnknownPermissionError);
    }
  });

  it("leaves every preset unchanged", () => {
    for (const preset of PRESETS) {
      expect(normalize(preset.permissions)).toEqual([...preset.permissions].sort());
    }
  });
});

describe("can", () => {
  it("checks membership", () => {
    expect(can(["agents.read"], "agents.read")).toBe(true);
    expect(can(new Set<string>(["agents.read"]), "agents.update")).toBe(false);
  });
});

describe("catalog.gen.ts drift with contracts/permissions.json", () => {
  it("has the same codes in the same order", () => {
    const codes = json.groups.flatMap((group) => group.actions.map((action) => `${group.key}.${action}`));
    expect([...PERMISSION_CODES]).toEqual(codes);
    expect(PERMISSION_GROUPS.map((group) => group.key)).toEqual(json.groups.map((group) => group.key));
  });

  it("has the same requires, presets and app proxy table", () => {
    expect(REQUIRES).toEqual(json.requires);
    expect(PRESETS.map((preset) => [preset.key, preset.permissions])).toEqual(
      json.presets.map((preset) => [preset.key, preset.permissions]),
    );
    expect(APP_PROXY_GROUPS).toEqual(Object.fromEntries(json.appProxy.map((e) => [e.prefix, e.group])));
  });

  it("only uses known codes", () => {
    const known = new Set<string>(PERMISSION_CODES);
    for (const preset of PRESETS) for (const code of preset.permissions) expect(known.has(code)).toBe(true);
    const typed: PermissionCode = "chat.use";
    expect(known.has(typed)).toBe(true);
  });
});
