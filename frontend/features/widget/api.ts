import { collectCursorPages, cursorPath, PAGE_SIZE } from "@/lib/pagination";
import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage } from "@/lib/api/client";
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
export const listVisitors = async (
  orgId: string,
  agentId: string,
  locale: Locale,
  cursor?: string,
): Promise<VisitorPage> => {
  const { data, page } = await apiFetchPage<WidgetVisitor[]>(WIDGET_PATHS.visitors(orgId, agentId, cursor), {
    locale,
  });
  return { items: data, nextCursor: page.cursor };
};

/** One page of core's default size; the visitor detail has no pager, so older conversations are not listed. */
export const listVisitorConversations = async (
  orgId: string,
  agentId: string,
  visitorId: string,
  locale: Locale,
): Promise<{ items: WidgetConversation[] }> => {
  const { data } = await apiFetchPage<WidgetConversation[]>(
    WIDGET_PATHS.visitorConversations(orgId, agentId, visitorId),
    { locale },
  );
  return { items: data };
};

/** The operator transcript: stored parts, unfiltered. */
export const getVisitorConversation = async (
  orgId: string,
  agentId: string,
  visitorId: string,
  conversationId: string,
  locale: Locale,
): Promise<WidgetConversation> => {
  const path = WIDGET_PATHS.visitorConversation(orgId, agentId, visitorId, conversationId);
  const detail = await apiFetch<WidgetConversation>(path, { locale });
  const messages = await collectCursorPages<NonNullable<WidgetConversation["messages"]>[number]>((cursor) =>
    apiFetchPage(cursorPath(`${path}/messages`, cursor, PAGE_SIZE.recents), { locale }),
  );
  return { ...detail, messages: messages.reverse() };
};

/** Removes the visitor, their conversations and messages; cost rows stay in the ledger, detached from the visitor. */
export const eraseVisitor = (orgId: string, agentId: string, visitorId: string, locale: Locale) =>
  apiFetch<undefined>(WIDGET_PATHS.visitor(orgId, agentId, visitorId), { method: "DELETE", locale });
