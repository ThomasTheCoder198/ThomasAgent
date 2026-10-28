const enc = encodeURIComponent;

/** `GET /api/v1/orgs/{orgId}/runs/{runId}/inspector` (M4.2-2): one run, its steps, their cost and trace links. */
export const INSPECTOR_PATHS = {
  inspection: (orgId: string, runId: string) => `/api/v1/orgs/${enc(orgId)}/runs/${enc(runId)}/inspector`,
  /** `POST` (6.1-7): copy the run's answered turn into the caller's eval candidates; 201 new, 200 already added. */
  evalCandidate: (orgId: string, runId: string) =>
    `/api/v1/orgs/${enc(orgId)}/runs/${enc(runId)}/eval-candidate`,
} as const;
