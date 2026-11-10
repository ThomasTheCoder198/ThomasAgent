import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const css = readFileSync(join(__dirname, "../app/globals.css"), "utf8");

function token(block: string, name: string): string {
  const m = block.match(new RegExp(name + ": *(#[0-9a-fA-F]{6})"));
  if (!m) throw new Error(`missing ${name}`);
  return m[1]!;
}
function lum(hex: string): number {
  const c: number[] = [1, 3, 5]
    .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0]! + 0.7152 * c[1]! + 0.0722 * c[2]!;
}
function ratio(a: string, b: string): number {
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi! + 0.05) / (lo! + 0.05);
}

describe("destructive button tokens", () => {
  const darkStart = css.lastIndexOf('[data-theme="dark"] {');
  const light = css.slice(0, darkStart);
  const dark = css.slice(darkStart);
  it.each([
    ["light", light],
    ["dark", dark],
  ])("%s: white text on the solid fill is at least 4.5:1", (_n, block) => {
    expect(token(block, "--destructive-foreground").toLowerCase()).toBe("#ffffff");
    expect(
      ratio(token(block, "--destructive-foreground"), token(block, "--destructive-solid")),
    ).toBeGreaterThanOrEqual(4.5);
  });
});
