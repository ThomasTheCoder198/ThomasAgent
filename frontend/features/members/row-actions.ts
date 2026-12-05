import type { Member } from "./contract";
import { normalizeEmail } from "./contract";
import { isWithin, type Held } from "./matrix";

export type RowAction = "edit" | "resend" | "copyLink" | "remove";

export type Caps = { update: boolean; create: boolean; delete: boolean };

/**
 * What the actor may do to one row. The server decides; this only hides what it would refuse (spec 5.4): nothing on
 * the actor's own row, nothing on a holder of permissions the actor lacks, and each action needs its own code.
 * "Resend" is for a pending or expired invitation only (an active member answers MEMBER_ALREADY_EXISTS), and the
 * login link is for an unexpired invitation whose email could not be sent (an expired one must be resent first).
 */
export function actionsFor(
  member: Member,
  ctx: { held: Held; selfEmail: string | null; caps: Caps },
): RowAction[] {
  const { held, selfEmail, caps } = ctx;
  if (selfEmail !== null && normalizeEmail(selfEmail) === member.email) return [];
  if (!isWithin(member.permissions, held)) return [];
  const actions: RowAction[] = [];
  if (caps.update) actions.push("edit");
  if (caps.create) actions.push(...inviteActions(member));
  if (caps.delete) actions.push("remove");
  return actions;
}

/** The actions that need `members.create`: they exist only for an invitation that has not been accepted. */
function inviteActions(member: Member): RowAction[] {
  if (member.status === "active") return [];
  const unsent = member.status === "invited" && member.emailStatus === "not_configured";
  return unsent ? ["resend", "copyLink"] : ["resend"];
}
