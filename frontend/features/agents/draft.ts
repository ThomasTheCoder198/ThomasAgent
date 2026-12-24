import type { Agent, AgentPatch } from "@/lib/core/types";
import { runeLength } from "@/lib/validation";

import {
  DEFAULT_ATTACHMENT_POLICY,
  type AttachmentPolicy,
  AGENT_DESCRIPTION_MAX,
  AGENT_INSTRUCTIONS_MAX,
  AGENT_NAME_MAX,
  agentRoles,
  type AgentRole,
} from "./contract";

/** What the settings tabs edit: a flat copy of the editable parts of an Agent. */
export type AgentDraft = {
  name: string;
  description: string;
  instructions: string;
  kbId: string;
  overrides: Partial<Record<AgentRole, string>>;
  attachmentPolicy: AttachmentPolicy;
};

function overridesOf(agent: Agent): Partial<Record<AgentRole, string>> {
  const stored = (agent.modelOverrides ?? {}) as Record<string, string | undefined>;
  const out: Partial<Record<AgentRole, string>> = {};
  for (const role of agentRoles) {
    const id = stored[role];
    if (typeof id === "string" && id !== "") out[role] = id;
  }
  return out;
}

export function fromAgent(agent: Agent): AgentDraft {
  return {
    name: agent.name,
    description: agent.description,
    instructions: agent.instructions,
    kbId: agent.kbId,
    overrides: overridesOf(agent),
    attachmentPolicy: agent.attachmentPolicy ?? DEFAULT_ATTACHMENT_POLICY,
  };
}

/** The smallest PATCH that turns the stored Agent into the draft; `null` clears a role override. */
export function diffDraft(agent: Agent, draft: AgentDraft): AgentPatch {
  const base = fromAgent(agent);
  const patch: AgentPatch = {};
  if (draft.name.trim() !== base.name) patch.name = draft.name.trim();
  // A description of only spaces means "no description"; send it as empty, not as spaces.
  const description = draft.description.trim() === "" ? "" : draft.description;
  if (description !== base.description) patch.description = description;
  if (draft.instructions !== base.instructions) patch.instructions = draft.instructions;
  if (draft.kbId !== base.kbId) patch.kbId = draft.kbId;
  if (draft.attachmentPolicy !== base.attachmentPolicy) patch.attachmentPolicy = draft.attachmentPolicy;
  const overrides = overridesDiff(base.overrides, draft.overrides);
  if (overrides) patch.modelOverrides = overrides;
  return patch;
}

/** `null` clears a role's pin; undefined when no role changed. */
function overridesDiff(
  base: AgentDraft["overrides"],
  next: AgentDraft["overrides"],
): AgentPatch["modelOverrides"] | undefined {
  const changed: Record<string, string | null> = {};
  for (const role of agentRoles) {
    if (base[role] !== next[role]) changed[role] = next[role] ?? null;
  }
  return Object.keys(changed).length > 0 ? (changed as AgentPatch["modelOverrides"]) : undefined;
}

export function isDirty(agent: Agent, draft: AgentDraft): boolean {
  return Object.keys(diffDraft(agent, draft)).length > 0;
}

export type DraftErrors = {
  name?: "required" | "tooLong";
  description?: "tooLong";
  instructions?: "tooLong";
  kbId?: "required";
};

/** Client-side checks that mirror core's validation, so an invalid draft never reaches the network. */
export function draftErrors(
  draft: Pick<AgentDraft, "name" | "description" | "instructions" | "kbId">,
): DraftErrors {
  const errors: DraftErrors = {};
  const name = draft.name.trim();
  if (name === "") errors.name = "required";
  else if (runeLength(name) > AGENT_NAME_MAX) errors.name = "tooLong";
  if (runeLength(draft.description) > AGENT_DESCRIPTION_MAX) errors.description = "tooLong";
  if (runeLength(draft.instructions) > AGENT_INSTRUCTIONS_MAX) errors.instructions = "tooLong";
  if (draft.kbId === "") errors.kbId = "required";
  return errors;
}

export function canSave(agent: Agent, draft: AgentDraft): boolean {
  return isDirty(agent, draft) && Object.keys(draftErrors(draft)).length === 0;
}
