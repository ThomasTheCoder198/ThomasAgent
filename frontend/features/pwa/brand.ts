/**
 * Identity of the installed app, shared by the web manifest and the root layout's metadata/viewport so the title bar,
 * splash screen and browser chrome never disagree. Colours are the light/dark sidebar paper of the Editorial Trust
 * theme (`--sidebar` / dark page), the surfaces a standalone window opens on.
 */
export const APP_NAME = "ThomasAgent";
export const APP_SHORT_NAME = "Thomas";
export const APP_DESCRIPTION = "ThomasAgent workspace";

export const THEME_COLOR = { light: "#F3E8D4", dark: "#15130F" } as const;

/** Icons drawn from the BrandMark (violet rounded square) on the light theme colour; the mark sits in the maskable safe zone. */
export const APP_ICONS = {
  any192: "/icons/icon-192.png",
  any512: "/icons/icon-512.png",
  maskable512: "/icons/maskable-512.png",
} as const;
