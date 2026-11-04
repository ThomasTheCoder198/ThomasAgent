import { describe, expect, it } from "vitest";

import { defaultInput, fieldsOf, inputOf, problemsOf } from "./draft";
import type { Widget } from "@/lib/core/types";

const fields = fieldsOf({
  ...defaultInput("en"),
  retentionDays: 90,
} as Widget);

describe("widget caps match numeric(12,4)", () => {
  it.each([0, 0.0001, 99_999_999.9999])("accepts %s without changing its meaning", (amount) => {
    const edited = { ...fields, daily: String(amount), visitor: String(amount) };
    expect(problemsOf(edited).daily).toBeUndefined();
    expect(problemsOf(edited).visitor).toBeUndefined();
    expect(inputOf(edited)).toMatchObject({ dailyUsd: amount, visitorDailyUsd: amount });
  });

  it("rejects amounts that exceed the server maximum", () => {
    const edited = { ...fields, daily: "100000000", visitor: "100000000" };
    expect(problemsOf(edited)).toMatchObject({ daily: "invalid", visitor: "invalid" });
  });
});
