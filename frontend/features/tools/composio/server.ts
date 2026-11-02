import "server-only";
import { serverFetchResult } from "@/lib/api/server";
import { TOOLS_PATHS } from "../contract";
import type { ComposioSettings } from "./types";
export const getComposio = (orgId: string) =>
  serverFetchResult<ComposioSettings>(TOOLS_PATHS.composio(orgId));
