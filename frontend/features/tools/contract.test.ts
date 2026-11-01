import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { MANIFEST_MAX_BYTES } from "./contract";
describe("manifest limit", () => {
  it("matches core's typed config default", () => {
    const yaml = readFileSync("../backend-core/internal/platform/config/config.yaml", "utf8");
    expect(yaml).toContain(`CORE_CUSTOM_APP_MANIFEST_MAX_BYTES: "${MANIFEST_MAX_BYTES}"`);
  });
});
