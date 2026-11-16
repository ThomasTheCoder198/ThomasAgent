"use client";

import { usePathname } from "next/navigation";
import { useState } from "react";

import { orgIdFromPath } from "./current";
import { knownOrg } from "./known-orgs";

/**
 * The workspace layout stays mounted when the operator switches org, so the org it resolved on the server goes
 * stale. The plate and the Knowledge Base link both read this one answer: the org in the live URL wins, off an org
 * page the last one seen stays until the server's org changes, and the server's org is the first-load fallback. Ids neither in `orgIds` nor seen by the switcher are ignored.
 */
export function useLiveOrgId(orgIds: readonly string[], serverOrgId: string | null): string | null {
  const pathId = orgIdFromPath(usePathname() ?? "");
  const valid = pathId && (orgIds.includes(pathId) || knownOrg(pathId)) ? pathId : null;
  const [memory, setMemory] = useState({ seenId: valid, serverOrgId });
  // A new server org (the switcher wrote the cookie and the layout re-rendered) outranks an org seen earlier in the URL.
  if (memory.serverOrgId !== serverOrgId) setMemory({ seenId: valid, serverOrgId });
  else if (valid && valid !== memory.seenId) setMemory({ seenId: valid, serverOrgId });
  return valid ?? memory.seenId ?? serverOrgId;
}
