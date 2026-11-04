import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { Widget, WidgetConversation, WidgetInput, WidgetVisitor } from "@/lib/core/types";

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

export type VisitorPage = { items: WidgetVisitor[]; nextCursor: string | null };

/** Most recently seen first; pass the previous page's `nextCursor` for the next one. */
export const listVisitors = (orgId: string, agentId: string, locale: Locale, cursor?: string) =>
  apiFetch<VisitorPage>(WIDGET_PATHS.visitors(orgId, agentId, cursor), { locale });

export const listVisitorConversations = (orgId: string, agentId: string, visitorId: string, locale: Locale) =>
  apiFetch<{ items: WidgetConversation[] }>(WIDGET_PATHS.visitorConversations(orgId, agentId, visitorId), {
    locale,
  });

/** The operator transcript: stored parts, unfiltered. */
export const getVisitorConversation = (
  orgId: string,
  agentId: string,
  visitorId: string,
  conversationId: string,
  locale: Locale,
) =>
  apiFetch<WidgetConversation>(WIDGET_PATHS.visitorConversation(orgId, agentId, visitorId, conversationId), {
    locale,
  });

/** Removes the visitor, their conversations and messages; cost rows stay in the ledger, detached from the visitor. */
export const eraseVisitor = (orgId: string, agentId: string, visitorId: string, locale: Locale) =>
  apiFetch<undefined>(WIDGET_PATHS.visitor(orgId, agentId, visitorId), { method: "DELETE", locale });
