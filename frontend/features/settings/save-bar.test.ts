import { describe, expect, it, vi } from "vitest";

import { combineCaps, saveBarState } from "./save-bar";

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

  it("sees the platform and org cap drafts as one: dirty when any is, valid when every edited one is", async () => {
    const draft = (dirty: boolean, valid = true) => ({
      dirty,
      valid,
      saving: false,
      save: vi.fn(async () => undefined),
      discard: vi.fn(),
    });
    const platform = draft(false, false); // unreadable but untouched: never blocks
    const org = draft(true);
    const both = combineCaps([platform, org]);
    expect(both).toMatchObject({ dirty: true, valid: true, saving: false });
    await both.save();
    expect(org.save).toHaveBeenCalledOnce();
    expect(platform.save).not.toHaveBeenCalled();
    both.discard();
    expect(platform.discard).toHaveBeenCalledOnce();
    expect(org.discard).toHaveBeenCalledOnce();
    expect(combineCaps([platform, draft(true, false)]).valid).toBe(false);
  });

  it("is saving while either is", () => {
    expect(saveBarState({ ...roles, saving: true }, caps).saving).toBe(true);
    expect(saveBarState(roles, { ...caps, saving: true }).saving).toBe(true);
  });
});
