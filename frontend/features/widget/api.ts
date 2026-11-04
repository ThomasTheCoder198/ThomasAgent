import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { Widget, WidgetInput } from "@/lib/core/types";

import { WIDGET_PATHS } from "./contract";

/** Creates the widget (new public key) or replaces its settings (key kept). */
export const putWidget = (orgId: string, agentId: string, input: WidgetInput, locale: Locale) =>
  apiFetch<Widget>(WIDGET_PATHS.widget(orgId, agentId), {
    method: "PUT",
    body: JSON.stringify(input),
    locale,
  });

/** The old key stops working at once. */
export const rotateWidgetKey = (orgId: string, agentId: string, locale: Locale) =>
  apiFetch<Widget>(WIDGET_PATHS.rotateKey(orgId, agentId), { method: "POST", locale });

export const deleteWidget = (orgId: string, agentId: string, locale: Locale) =>
  apiFetch<{ removedConversations: number }>(WIDGET_PATHS.widget(orgId, agentId), {
    method: "DELETE",
    locale,
  });
