---
version: alpha
name: iFixAi Editorial Trust
description: A warm, high-contrast trust-first landing system mixing newsroom urgency with playful AI confidence.
colors:
  primary: "#6366F1"
  secondary: "#1D1A15"
  tertiary: "#FFFDF8"
  neutral: "#F3E8D4"
  surface: "#FFFFFF"
  on-surface: "#1D1A15"
  error: "#D93B30"
  success: "#1C9C4A"
  warning: "#F4B400"
  muted: "#8A7D67"
  border: "#1D1A15"
  accent-soft: "#E9E3FF"
typography:
  headline-display:
    fontFamily: "Inter"
    fontSize: "59px"
    fontWeight: 800
    lineHeight: 1.02
    letterSpacing: "-0.04em"
  headline-lg:
    fontFamily: "Newsreader"
    fontSize: "43px"
    fontWeight: 500
    lineHeight: 1.18
    letterSpacing: "-0.01em"
  headline-md:
    fontFamily: "Inter"
    fontSize: "31px"
    fontWeight: 800
    lineHeight: 1.15
    letterSpacing: "-0.03em"
  headline-sm:
    fontFamily: "Inter"
    fontSize: "22px"
    fontWeight: 500
    lineHeight: 1.18
    letterSpacing: "0em"
  body-lg:
    fontFamily: "Inter"
    fontSize: "18px"
    fontWeight: 500
    lineHeight: 1.55
    letterSpacing: "0em"
  body-md:
    fontFamily: "Inter"
    fontSize: "16px"
    fontWeight: 500
    lineHeight: 1.5
    letterSpacing: "0em"
  body-mono:
    fontFamily: "IBM Plex Mono"
    fontSize: "16px"
    fontWeight: 500
    lineHeight: 1.5
    letterSpacing: "0.14em"
  label-lg:
    fontFamily: "Inter"
    fontSize: "15px"
    fontWeight: 600
    lineHeight: 1.1
    letterSpacing: "0em"
  label-md:
    fontFamily: "Inter"
    fontSize: "14px"
    fontWeight: 600
    lineHeight: 1.1
    letterSpacing: "0.02em"
  label-sm:
    fontFamily: "IBM Plex Mono"
    fontSize: "12px"
    fontWeight: 500
    lineHeight: 1.1
    letterSpacing: "0.14em"
  caption:
    fontFamily: "IBM Plex Mono"
    fontSize: "12px"
    fontWeight: 500
    lineHeight: 1.4
    letterSpacing: "0.12em"
  overline:
    fontFamily: "IBM Plex Mono"
    fontSize: "11px"
    fontWeight: 500
    lineHeight: 1.1
    letterSpacing: "0.16em"
rounded:
  none: "0px"
  sm: "4px"
  md: "10px"
  lg: "14px"
  xl: "18px"
  full: "9999px"
spacing:
  xs: "2px"
  sm: "10px"
  md: "18px"
  lg: "32px"
  xl: "88px"
  gutter: "24px"
  section: "96px"
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.surface}"
    typography: "{typography.label-lg}"
    rounded: "{rounded.md}"
    padding: "13px 26px"
    height: "54px"
  button-secondary:
    backgroundColor: "transparent"
    textColor: "{colors.on-surface}"
    typography: "{typography.label-lg}"
    rounded: "{rounded.md}"
    padding: "13px 26px"
    height: "54px"
  button-tertiary:
    backgroundColor: "{colors.tertiary}"
    textColor: "{colors.on-surface}"
    typography: "{typography.label-md}"
    rounded: "{rounded.sm}"
    padding: "9px 14px"
    height: "36px"
  card:
    backgroundColor: "#FFFDF8"
    textColor: "{colors.on-surface}"
    rounded: "{rounded.sm}"
    padding: "9px 12px"
    size: "auto"
  input:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.on-surface}"
    rounded: "{rounded.sm}"
    padding: "10px 12px"
    height: "44px"
  chip:
    backgroundColor: "#F5EEE1"
    textColor: "{colors.on-surface}"
    rounded: "{rounded.full}"
    padding: "6px 10px"
    height: "28px"
# iFixAi Editorial Trust

## Overview
The interface feels like a refined editorial landing page with a playful, AI-native edge. It balances seriousness and confidence through strong typography, a warm cream backdrop, and vivid violet accents that signal modern software without feeling cold. The tone is professional but not sterile, with dense information presented in a spacious, highly legible layout.

## Colors
- **Primary (#6366F1):** The signature violet accent used for the main CTA, active states, and highlighted product moments. It gives the brand its modern AI energy and is the strongest color signal in the interface.
- **Secondary (#1D1A15):** A deep ink black used for headlines, body text, strokes, and structural elements. It provides the crisp, editorial contrast that makes the page feel authoritative.
- **Tertiary (#FFFDF8):** A soft warm white used for cards and surfaces that need subtle separation from the beige page background. It preserves the handcrafted, printed feel.
- **Neutral (#F3E8D4):** The warm paper-like background tone that supports the dotted pattern and keeps the page from feeling too clinical.
- **Surface (#FFFFFF):** Clean white reserved for lighter controls and utility surfaces where maximum contrast is needed.
- **On-surface (#1D1A15):** Primary readable text color across content, labels, and UI chrome.
- **Error (#D93B30):** Used for destructive or risky states, especially alerts and status pills that need immediate attention.
- **Success (#1C9C4A):** Used for pass states, confirmations, and positive audit outcomes.
- **Warning (#F4B400):** A caution accent for badges and credibility markers where attention is needed without escalation.
- **Muted (#8A7D67):** A subdued warm gray-brown for supporting metadata and secondary copy.
- **Border (#1D1A15):** The bold outline color that defines the system’s graphic, stamped-in look.
- **Accent-soft (#E9E3FF):** A pale lavender support tone for selected regions and softer emphasis around the primary violet.

## Typography
The system mixes three distinct voices: Inter for modern interface clarity, Newsreader for editorial sophistication, and IBM Plex Mono for technical/credential-like messaging. Headlines rely on high weight and tight tracking, especially the large hero title, which uses a dramatic sans-serif display treatment. The serif headline level adds a more literary, trust-building tone, while mono styles are used for labels, captions, and machine-flavored cues; these often appear in uppercase with increased letter spacing to create a stamped, systemized feel.

## Layout
The page uses a wide, two-column hero composition with generous negative space and a fixed-max-width feel rather than a fully fluid, edge-to-edge layout. Large horizontal breathing room is paired with strong vertical rhythm: compact metadata clusters, then prominent heading blocks, then clearly separated CTAs and supporting proof. Spacing follows a simple scale anchored by 2px, 10px, 18px, 32px, and 88px, which creates a mix of tight interface details and dramatic section-level gaps.

## Elevation & Depth
Depth is created through bold dark outlines, layered shadows, and slightly inset or lifted cards rather than soft blur-heavy elevation. Primary buttons and cards use a double-shadow effect that feels physical and sticker-like, while the UI panel on the right reads as a framed artifact. The system is not flat; hierarchy comes from contrast, borders, and stacked surfaces more than from subtle tonal gradients.

## Shapes
The shape language is pragmatic and slightly playful. Cards and inputs favor small radii for a crisp, utility-first feel, while primary buttons are a bit more rounded to make the CTA feel friendlier and more clickable. Full-pill shapes are reserved for status chips and compact badges, reinforcing the contrast between control surfaces and lightweight indicators.

## Components
Buttons are the most expressive component in the system. `button-primary` is a violet filled CTA with bold text, strong border treatment, and a tactile shadow; it should be used for the main action only. `button-secondary` is minimalist and transparent, relying on text and border rhythm rather than fill. `button-tertiary` and chip-like actions should stay compact, with smaller padding and a calmer visual presence. Hover states should intensify contrast or shift to a slightly richer violet, but should never lose the dark structural outline.

Cards use the warm `#FFFDF8` surface with a dark border and minimal radius, keeping content containers readable and tactile. They should feel like clipped paper or interface panels, not floating glass. Inputs should follow the same border language as cards, with a clean white or warm-white fill, generous padding, and clear focus states that can reuse the primary violet as a ring or border cue.

Chips and pills are used for statuses such as AUDITING, HIGH, and OK. These should be compact, rounded, and color-coded: error for risk, success for good states, and a softer blue-violet or neutral treatment for neutral process states. Lists inside cards should remain highly structured, with simple dividers, compact iconography, and strong alignment rather than decorative nesting.

## App adaptation (core frontend, owner 2026-11-05)
Light theme retains the original app layering: main/chat `--background` #FFFDF8, popovers and menus #FAF3E4 (owner 2026-11-11: visibly cream, a step lighter than the sidebar; #FFFDF8 still read as white), cards #FFFFFF, sidebar and muted surfaces #F3E8D4, sidebar accent #EADCC2, and white form fields through `--field`. OS windows retain `--os-bg` #ECE4D6 and `--os-surface` #FFFDF8. Containers and floating layers use `--border`, now the same soft hairline as `--divider` (ink at 18%; owner 2026-11-11: no black borders on shared components). Fields use `--input`, a warm mid-brown (#8A7D67) so their edge keeps 3:1; ink `--outline` stays only on the primary button sticker and the composer. Dark theme retains its own values.
Brand violet `--brand` (#6366F1) and `--error-solid` (#D93B30) paint rings, focus borders, dots, bars and the os-window stripe only. Text and fills that carry text keep the AA values `--primary` / `--destructive` (#B8302A, darkened from #C5352B so it clears 4.5:1 on the sandy page); links on paper use `--link` (the darker primary).
Type, measure and geometry are theme tokens in `app/globals.css` (`text-caption` 13px, `text-body` 15px, `text-overline`, `text-page-title`, `text-hero`, `text-stat`, `max-w-copy/lede/title/name`, `w-rail`, `--layer-*`); components use these names, never arbitrary values.
A settings row (`SettingsSection`) puts its title on the first text line of the control side (a field label or a sentence). A row that opens with one button, field or segmented control sets `alignControl`: from lg the title line is 36px tall and centres the text, so the title and that control share one centre line instead of the control hanging 6px below the title. The "Continue with Google" button is the outline button on the `--field` surface (not a fixed white slab) with a 20px mark and 12px gap, so it reads as a sibling of the email and password fields in light and dark.

Kept from the app's own rules, not adopted from this file: sentence-case chips (no uppercase mono), the sticker shadow on the primary button and composer only, 400 body weight, and a plain page without the dotted pattern.

## Selection containers (owner 2026-11-10, FB-22)
One rule for every control that holds options (segmented controls, option groups, tracks, tab rails): **one border per nesting level**. The container owns the border; the selected option is a fill (card on the secondary track) or a single accent indicator (the 2px tab underline), never a second bordered box, and never a shadow (the lift shadow is for floating layers). Inner radius is concentric: outer radius minus outer border minus padding (`rounded-md` track, 1px border, `p-0.5` -> `calc(var(--radius-md) - 3px)`). No card inside a card. Selected and unselected text keep >= 4.5:1 contrast, the focus ring stays visible, and each option keeps the 44px touch height below md. A sliding pill measures its layout only when its own group's value changes (`layoutDependency`), so a sibling resizing never animates it.

## Required fields (owner 2026-11-10, FB-26; replaces the FB-18 legend)
A required field is marked by a red `*` (the destructive text token) right after its label, nothing else: no "* required" / "* bắt buộc" legend anywhere. The `*` stays `aria-hidden`; screen readers get `aria-required` on the control.

## Agent tool sources and ruled lists (2026-11-12, coordinator default; owner may revise)
The Agent Tools tab's source picker groups Apps, MCP servers and Composio under a line-dot heading ("{on} of {total} on"), with ruled rows and no box. Every source is already in memory, so each group pages with the `Pager` at 10 rows, not 5 (a 120-server org is 12 pages, not 24) and not infinite scroll (the floating Save bar sits at the bottom, and a page of 10 keeps the group inside one desktop viewport). Search (name or slug) and an All / On / Needs attention scope appear once sources outgrow one page. Ruled lists draw one hairline per level in the soft `divider` colour: rows divide each other, the list has a top rule at most and no ink rule; a list never adds a bottom rule directly above a section divider. Composio catalog logos are 24px, the height of the name line.

## Agent MCP tab (2026-11-16)
The Agent **MCP** tab (after Widget) follows `.impeccable/surfaces/agent-mcp.md`: `SettingsSection` rows for address, keys, connect command and outside facts; keys in a `Table` with success/warning/destructive `Badge` status and one `DropdownMenu` per key; one primary button. The one-time key reveal is a dialog that Escape and outside clicks cannot dismiss until "Đã lưu key"; revoke is an `AlertDialog` with the destructive button. When the server is off the tab still shows, with Create disabled and its reason.

## Code in answers (2026-11-14, coordinator default; owner may revise)
The design system had no code treatment, so an answer's fenced block and inline `code` read as prose. A fenced block is a flat `--muted` surface with a `--border` hairline and `rounded-sm` (4px, the same scale as the answer's tables), no shadow and no gradient. Its header row carries the language in mono `text-xs` `--muted-foreground` ("Code" / "Mã" when the fence names none) and a ghost icon-sm Copy button that turns into a check for 1.6s (the `MessageFoot` pattern; a failed copy goes through `notify.error`). The body is IBM Plex Mono (`font-mono`) at `text-caption` (13px) with `p-4`, `whitespace-pre` and `overflow-x-auto`: code never wraps and a long line scrolls inside the block, never the page; the scroller is focusable so a keyboard user can scroll it. Inline `code` is `--muted` fill, `rounded-sm`, `px-1 py-0.5`, mono `text-caption`, no border. Both follow the theme through `--muted`/`--border`; there is no syntax highlighting (no library is installed, and a single ink colour keeps both themes AA).

## Do's and Don'ts
- Do keep the palette warm and high-contrast, with violet as the only dominant accent.
- Do use Inter for interface clarity and reserve Newsreader for editorial or trust-building headlines.
- Do preserve the bold outline-and-shadow look on primary actions and key cards.
- Do use mono styling for machine, audit, and metadata cues so the system feels technical and credible.
- Don't introduce soft pastel gradients, glassmorphism, or low-contrast grays that weaken the brand voice.
- Don't round every component equally; keep cards crisp and buttons slightly friendlier.
- Don't overuse the primary violet outside of CTAs, active states, and focal highlights.
- Don't make the layout overly dense; the design depends on measured whitespace to feel trustworthy.
- Do load long lists the way the task needs: infinite scroll (`useCursorList`, 20 rows; the org switcher 5) for pickers, menus, sidebars and the Agents / Knowledge Base lists; paged lists with the `Pager` (5 rows) for the Tools surfaces. Never render an unbounded list.
- Do truncate user-controlled text: a `min-w-0` parent, `truncate` (or `line-clamp-2` for titles) and `title={full}`. A name inside a delete confirmation wraps instead, so the user reads what they delete.
- Do keep the mobile nav drawer frameless (no OsWindow chrome): its close button is a normal child of the sidebar header, never positioned against the sheet.
