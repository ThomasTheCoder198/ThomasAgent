import { describe, expect, it, vi } from "vitest";

import { combineSaveParts, type SavePart } from "./combine-save";

function part(over: Partial<SavePart> = {}): SavePart {
  return {
    dirty: false,
    canSave: false,
    saving: false,
    persist: vi.fn(async () => true),
    discard: vi.fn(),
    ...over,
  };
}

describe("combineSaveParts", () => {
  it("is dirty when any part is, and saving while any part is or the sequence runs", () => {
    expect(combineSaveParts([part(), part()]).dirty).toBe(false);
    expect(combineSaveParts([part(), part({ dirty: true, canSave: true })]).dirty).toBe(true);
    expect(combineSaveParts([part(), part({ saving: true })]).saving).toBe(true);
  });

  it("can save only when every dirty part can; a clean part never blocks", () => {
    const ok = part({ dirty: true, canSave: true });
    const blocked = part({ dirty: true, canSave: false });
    const clean = part({ canSave: false });
    expect(combineSaveParts([ok, clean]).canSave).toBe(true);
    expect(combineSaveParts([ok, blocked]).canSave).toBe(false);
    expect(combineSaveParts([clean]).canSave).toBe(false);
  });

  it("saves the dirty parts in order and stops at the first failure", async () => {
    const order: string[] = [];
    const a = part({ dirty: true, canSave: true, persist: async () => (order.push("a"), true) });
    const clean = part({ persist: async () => (order.push("clean"), true) });
    const b = part({ dirty: true, canSave: true, persist: async () => (order.push("b"), false) });
    const c = part({ dirty: true, canSave: true, persist: async () => (order.push("c"), true) });
    await combineSaveParts([a, clean, b, c]).save();
    expect(order).toEqual(["a", "b"]);
  });

  it("discards every part", () => {
    const a = part({ dirty: true });
    const b = part({ dirty: true });
    combineSaveParts([a, b]).discard();
    expect(a.discard).toHaveBeenCalledOnce();
    expect(b.discard).toHaveBeenCalledOnce();
  });
});
