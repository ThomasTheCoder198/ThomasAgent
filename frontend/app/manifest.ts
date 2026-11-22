import type { MetadataRoute } from "next";

import { APP_DESCRIPTION, APP_ICONS, APP_NAME, APP_SHORT_NAME, THEME_COLOR } from "@/features/pwa/brand";

/** Served at /manifest.webmanifest; the proxy matcher leaves it public so a logged-out browser can install the app. */
export default function manifest(): MetadataRoute.Manifest {
  return {
    name: APP_NAME,
    short_name: APP_SHORT_NAME,
    description: APP_DESCRIPTION,
    start_url: "/",
    scope: "/",
    display: "standalone",
    theme_color: THEME_COLOR.light,
    background_color: THEME_COLOR.light,
    icons: [
      { src: APP_ICONS.any192, sizes: "192x192", type: "image/png", purpose: "any" },
      { src: APP_ICONS.any512, sizes: "512x512", type: "image/png", purpose: "any" },
      { src: APP_ICONS.maskable512, sizes: "512x512", type: "image/png", purpose: "maskable" },
    ],
  };
}
