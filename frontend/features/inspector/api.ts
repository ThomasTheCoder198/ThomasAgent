import { defaultLocale, type Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { RunInspection } from "@/lib/core/types";

import { INSPECTOR_PATHS } from "./contract";

/** Another org's or user's run is a plain 404 `NOT_FOUND`, like an unknown id. */
export const getInspection = (orgId: string, runId: string, locale: Locale = defaultLocale) =>
  apiFetch<RunInspection>(INSPECTOR_PATHS.inspection(orgId, runId), { locale });
