import { VISITOR_SHORT_ID_LENGTH } from "../contract";

/** What the operator reads for a visitor: the name, else the email, else the start of the id. */
export function visitorLabel(v: { id: string; name?: string | null; email?: string | null }): string {
  return v.name || v.email || v.id.slice(0, VISITOR_SHORT_ID_LENGTH);
}
