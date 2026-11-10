/** One independently persisted part of a page that shares a single Save bar. */
export type SavePart = {
  dirty: boolean;
  canSave: boolean;
  saving: boolean;
  /** Resolves true when the part was stored; it reports its own failure (toast), so a false only stops the sequence. */
  persist: () => Promise<boolean>;
  discard: () => void;
};

/**
 * The agent profile and its tool sources are two resources behind two endpoints but one page, so they share one bar:
 * dirty when either is, Save writes the dirty parts in order and stops at the first failure (that part's toast has
 * already named it, and the untouched parts stay dirty for a retry), Discard restores every part.
 * A clean part never blocks Save.
 */
export function combineSaveParts(parts: SavePart[]) {
  const dirty = parts.some((part) => part.dirty);
  return {
    dirty,
    canSave: dirty && parts.every((part) => !part.dirty || part.canSave),
    saving: parts.some((part) => part.saving),
    save: async () => {
      for (const part of parts.filter((p) => p.dirty)) {
        if (!(await part.persist())) return;
      }
    },
    discard: () => parts.forEach((part) => part.discard()),
  };
}
