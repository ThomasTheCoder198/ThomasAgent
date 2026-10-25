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
