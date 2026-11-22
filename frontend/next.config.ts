import { withSerwist } from "@serwist/turbopack";
import type { NextConfig } from "next";
import createNextIntlPlugin from "next-intl/plugin";

import { env } from "./lib/env";

const withNextIntl = createNextIntlPlugin("./i18n/request.ts");

/**
 * Spike S8: stock Next cuts a proxied response that is quiet for about 30 s. Core heartbeats every 15 s and a run
 * lasts at most 5 minutes (CORE_CHAT_RUN_DEADLINE), so the rewrite must outlive a whole run with margin.
 */
export const PROXY_TIMEOUT_MS = 360_000;

/** The service worker route (`app/serwist/[path]`); see features/pwa/registration.ts. */
const SW_ROUTE = "/serwist/:path*";

const nextConfig: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
  experimental: { proxyTimeout: PROXY_TIMEOUT_MS },
  async headers() {
    // A cached worker script would keep users on an old deploy; scope "/" lets /serwist/sw.js control the whole app.
    return [
      {
        source: SW_ROUTE,
        headers: [
          { key: "Cache-Control", value: "no-cache, no-store, must-revalidate" },
          { key: "Service-Worker-Allowed", value: "/" },
        ],
      },
    ];
  },
  async rewrites() {
    return [{ source: "/api/v1/:path*", destination: `${env.WEB_CORE_URL}/api/v1/:path*` }];
  },
};

export default withSerwist(withNextIntl(nextConfig));
