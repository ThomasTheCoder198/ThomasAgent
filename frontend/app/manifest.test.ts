import { existsSync } from "node:fs";
import path from "node:path";

import { describe, expect, it } from "vitest";

import { THEME_COLOR } from "@/features/pwa/brand";
import manifest from "./manifest";

const PUBLIC_DIR = path.join(import.meta.dirname, "..", "public");
const LIGHT_THEME = "#F3E8D4";

describe("web app manifest", () => {
  const m = manifest();

  it("names the installed app and opens standalone at the root", () => {
    expect(m.name).toBe("ThomasAgent");
    expect(m.short_name).toBe("Thomas");
    expect(m.display).toBe("standalone");
    expect(m.start_url).toBe("/");
  });

  it("paints the splash and title bar with the light theme colour of the viewport", () => {
    // The root layout's viewport.themeColor reads the same constant for its light entry.
    expect(THEME_COLOR.light).toBe(LIGHT_THEME);
    expect(m.theme_color).toBe(LIGHT_THEME);
    expect(m.background_color).toBe(LIGHT_THEME);
  });

  it("lists 192 and 512 icons and a maskable one", () => {
    const icons = m.icons ?? [];
    expect(icons.some((i) => i.sizes === "192x192" && i.purpose !== "maskable")).toBe(true);
    expect(icons.some((i) => i.sizes === "512x512" && i.purpose !== "maskable")).toBe(true);
    expect(icons.some((i) => i.purpose === "maskable")).toBe(true);
  });

  it("points every icon at a real file in public/", () => {
    for (const icon of m.icons ?? []) {
      expect(icon.type).toBe("image/png");
      expect(existsSync(path.join(PUBLIC_DIR, icon.src))).toBe(true);
    }
  });
});
