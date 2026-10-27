const enc = encodeURIComponent;

/** `GET /api/v1/orgs/{orgId}/runs/{runId}/inspector` (M4.2-2): one run, its steps, their cost and trace links. */
export const INSPECTOR_PATHS = {
  inspection: (orgId: string, runId: string) => `/api/v1/orgs/${enc(orgId)}/runs/${enc(runId)}/inspector`,
} as const;
