import { describe, expect, it } from "vitest";

import {
  formatBytes,
  formatCost,
  formatCostExact,
  formatPercent,
  formatScore,
  formatSeconds,
} from "./format";

describe("formatBytes", () => {
  it("uses the largest unit that keeps the number at least 1", () => {
    expect(formatBytes(512, "en")).toBe("512 byte");
    expect(formatBytes(8_412, "en")).toBe("8.2 kB");
    expect(formatBytes(5_400_000, "en")).toBe("5.1 MB");
  });

  it("follows the locale's decimal separator", () => {
    expect(formatBytes(8_412, "vi")).toBe("8,2 kB");
  });
});

describe("formatSeconds / formatPercent", () => {
  it("keeps one decimal for durations and small percentages", () => {
    expect(formatSeconds(1200, "en")).toBe("1.2");
    expect(formatPercent(0.017, "en")).toBe("1.7");
    expect(formatPercent(0.42, "en")).toBe("42");
  });
});

describe("formatCostExact", () => {
  it("keeps the ledger's six decimals where formatCost rounds a cheap call to zero", () => {
    expect(formatCost(0.000019, "en")).toBe("$0.00");
    expect(formatCostExact(0.000019, "en")).toBe("$0.000019");
    expect(formatCostExact(0.00093, "en")).toBe("$0.00093");
  });

  it("shows a priced zero at the ledger's own precision, not as a two-decimal outlier", () => {
    expect(formatCostExact(0, "en")).toBe("$0.000000");
    expect(formatCostExact(0, "vi").replace(/\s/g, " ")).toBe("0,000000 US$");
  });

  it("keeps a cent amount unchanged", () => {
    expect(formatCostExact(1.5, "en")).toBe("$1.50");
  });
});

describe("formatScore", () => {
  it("rounds a retrieval score to two decimals with the locale's decimal separator", () => {
    expect(formatScore(0.6584437, "en")).toBe("0.66");
    expect(formatScore(0.6584437, "vi")).toBe("0,66");
    expect(formatScore(0.5, "vi")).toBe("0,50");
  });
});
