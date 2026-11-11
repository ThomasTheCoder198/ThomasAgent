"use client";

import { useState } from "react";

import { COMPOSIO_LOGO_PX } from "./constants";

const HTTPS = "https://";

/**
 * The toolkit's logo in a fixed square, so rows do not shift while images load. A logo that is not https, or fails to
 * load, becomes the toolkit's initial. The request carries no referrer.
 */
export function ToolkitLogo({ name, url }: { name: string; url?: string }) {
  const [failed, setFailed] = useState(false);
  const box = { width: COMPOSIO_LOGO_PX, height: COMPOSIO_LOGO_PX };
  if (!url?.startsWith(HTTPS) || failed) {
    return (
      <span
        aria-hidden
        style={box}
        className="bg-secondary text-secondary-foreground flex shrink-0 items-center justify-center rounded-sm text-base font-semibold uppercase"
      >
        {name.trim().charAt(0) || "?"}
      </span>
    );
  }
  return (
    // A plain img: the logo host is Composio's CDN, not worth the image optimizer.
    // eslint-disable-next-line @next/next/no-img-element
    <img
      src={url}
      alt=""
      loading="lazy"
      referrerPolicy="no-referrer"
      onError={() => setFailed(true)}
      style={box}
      className="shrink-0 rounded-sm object-contain"
    />
  );
}
