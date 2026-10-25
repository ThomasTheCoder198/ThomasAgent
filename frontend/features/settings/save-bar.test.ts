import { describe, expect, it } from "vitest";

import { saveBarState } from "./save-bar";

const roles = { dirty: false, editable: true, saving: false };
const caps = { dirty: false, valid: true, saving: false };

describe("saveBarState", () => {
  it("is dirty when either the roles or the caps are", () => {
    expect(saveBarState(roles, caps).dirty).toBe(false);
    expect(saveBarState({ ...roles, dirty: true }, caps).dirty).toBe(true);
    expect(saveBarState(roles, { ...caps, dirty: true }).dirty).toBe(true);
  });

  it("lets a role edit save when the budget could not be read (its empty caps are not valid, but not edited)", () => {
    const unreadable = { dirty: false, valid: false, saving: false };
    expect(saveBarState({ ...roles, dirty: true }, unreadable).canSave).toBe(true);
  });

  it("blocks Save only when the caps being edited are invalid", () => {
    expect(saveBarState({ ...roles, dirty: true }, { ...caps, dirty: true, valid: false }).canSave).toBe(
      false,
    );
    expect(saveBarState(roles, { ...caps, dirty: true, valid: true }).canSave).toBe(true);
  });

  it("saves edited caps even on the org tab without an org", () => {
    expect(saveBarState({ ...roles, editable: false }, { ...caps, dirty: true }).canSave).toBe(true);
    expect(saveBarState({ ...roles, editable: false }, caps).canSave).toBe(false);
  });

  it("is saving while either is", () => {
    expect(saveBarState({ ...roles, saving: true }, caps).saving).toBe(true);
    expect(saveBarState(roles, { ...caps, saving: true }).saving).toBe(true);
  });
});
