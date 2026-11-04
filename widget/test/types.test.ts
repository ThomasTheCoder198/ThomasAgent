import { expectTypeOf, it } from "vitest";
import type { components } from "../../frontend/lib/core/api.gen";
import type {
  VisitorIdentityInput,
  VisitorSession,
  VisitorSessionInput,
  WidgetCitationLocator,
  WidgetCitationLocatorViewer,
  WidgetConfigPublic,
  WidgetConversation,
} from "../src/types";

it("uses the task gen public API schemas without a copied contract", () => {
  expectTypeOf<WidgetConfigPublic>().toEqualTypeOf<components["schemas"]["WidgetConfigPublic"]>();
  expectTypeOf<VisitorSessionInput>().toEqualTypeOf<components["schemas"]["VisitorSessionInput"]>();
  expectTypeOf<VisitorSession>().toEqualTypeOf<components["schemas"]["VisitorSession"]>();
  expectTypeOf<VisitorIdentityInput>().toEqualTypeOf<
    components["schemas"]["VisitorIdentityInput"]
  >();
  expectTypeOf<WidgetConversation>().toEqualTypeOf<components["schemas"]["WidgetConversation"]>();
  expectTypeOf<WidgetCitationLocator>().toEqualTypeOf<
    components["schemas"]["WidgetCitationLocator"]
  >();
  expectTypeOf<WidgetCitationLocatorViewer>().toEqualTypeOf<
    components["schemas"]["WidgetCitationLocatorViewer"]
  >();
});
