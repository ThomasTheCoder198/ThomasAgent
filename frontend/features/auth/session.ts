import "server-only";

import { redirect } from "next/navigation";

import { ApiError } from "@/lib/api/client";
import { serverFetch } from "@/lib/api/server";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { AUTH_PATHS, HOME_ROUTE, loginUrl } from "./paths";
import type { Me, SessionUser } from "./types";

export type { Me, SessionUser } from "./types";

const SIGNED_OUT_CODES = new Set<string>([ErrorCode.UNAUTHENTICATED, ErrorCode.AUTH_SESSION_EXPIRED]);

/** The signed-in identity; a signed-out session redirects to login and returns to `nextPath` afterwards. */
export async function getMe(nextPath: string = HOME_ROUTE): Promise<Me> {
  try {
    return await serverFetch<Me>(AUTH_PATHS.me);
  } catch (err) {
    if (err instanceof ApiError && SIGNED_OUT_CODES.has(err.code)) {
      redirect(loginUrl(nextPath));
    }
    throw err;
  }
}

export async function requireUser(nextPath: string): Promise<SessionUser> {
  return (await getMe(nextPath)).user;
}
