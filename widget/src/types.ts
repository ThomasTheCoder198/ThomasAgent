import type { components } from "../../frontend/lib/core/api.gen";

// Type-only aliases reuse task gen's output without shipping frontend code or a second schema.
type Schemas = components["schemas"];
export type WidgetConfigPublic = Schemas["WidgetConfigPublic"];
export type VisitorSessionInput = Schemas["VisitorSessionInput"];
export type VisitorSession = Schemas["VisitorSession"];
export type VisitorIdentityInput = Schemas["VisitorIdentityInput"];
export type WidgetConversation = Schemas["WidgetConversation"];
export type WidgetCitationLocator = Schemas["WidgetCitationLocator"];
export type WidgetCitationLocatorViewer = Schemas["WidgetCitationLocatorViewer"];
