type Roles = { dirty: boolean; editable: boolean; saving: boolean };
type Caps = { dirty: boolean; valid: boolean; saving: boolean };

/**
 * The page's one Save bar covers two resources: the role draft and the Budget guard caps. It is dirty when either is.
 * The caps only block a save when they are what is being edited: a cap core could not send (the budget read failed)
 * must never lock the role edits.
 */
export function saveBarState(roles: Roles, caps: Caps) {
  return {
    dirty: roles.dirty || caps.dirty,
    canSave: (!caps.dirty || caps.valid) && (roles.editable || caps.dirty),
    saving: roles.saving || caps.saving,
  };
}

/** A cap draft the page owns: the platform's Budget guard caps or the org tab's own caps (M6 6.2-5). */
type CapsDraft = Caps & { save: () => Promise<void>; discard: () => void };

/**
 * The page's cap drafts seen as one for the Save bar and the "leave this tab?" prompt: dirty or saving when any is,
 * valid when every edited one is. Save writes only the edited drafts; discard resets all of them.
 */
export function combineCaps(drafts: CapsDraft[]): CapsDraft {
  const edited = drafts.filter((draft) => draft.dirty);
  return {
    dirty: edited.length > 0,
    valid: edited.every((draft) => draft.valid),
    saving: drafts.some((draft) => draft.saving),
    save: async () => {
      await Promise.all(edited.map((draft) => draft.save()));
    },
    discard: () => drafts.forEach((draft) => draft.discard()),
  };
}
