import { defaultLocale, type Locale } from "@/i18n/config";
import { apiFetchStatus } from "@/lib/api/client";
import type { AddEvalCandidateRequest, EvalCandidate } from "@/lib/core/types";

import { INSPECTOR_PATHS } from "./contract";

const HTTP_OK = 200;

export type EvalCandidateLabel = AddEvalCandidateRequest["label"];

/** The order the labels are offered in. */
export const EVAL_CANDIDATE_LABELS: readonly EvalCandidateLabel[] = ["good", "bad", "needs_review"];

export type AddedCandidate = { candidate: EvalCandidate; alreadyAdded: boolean };

/**
 * `POST …/runs/{runId}/eval-candidate`. Only the label and the note are sent: core reads the question, history,
 * answer and sources from the stored conversation. A repeat for the same run is 200 with the stored candidate.
 */
export async function addEvalCandidate(
  orgId: string,
  runId: string,
  body: AddEvalCandidateRequest,
  locale: Locale = defaultLocale,
): Promise<AddedCandidate> {
  const { data, status } = await apiFetchStatus<EvalCandidate>(INSPECTOR_PATHS.evalCandidate(orgId, runId), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });
  return { candidate: data, alreadyAdded: status === HTTP_OK };
}
