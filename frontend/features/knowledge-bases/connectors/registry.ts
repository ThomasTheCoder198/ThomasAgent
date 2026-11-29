import { HardDrive, type LucideIcon } from "lucide-react";
import type { ComponentType } from "react";

import { GoogleConnectionBody } from "@/features/google/components/GoogleConnectCard";
import { GOOGLE_CONNECTOR_ID } from "@/features/google/contract";

/** One connector of an org: the row's words come from `messages` (`<namespace>.title` / `.hint`), the body is its own. */
export type ConnectorDescriptor = {
  id: string;
  /** The `messages` namespace holding `title` and `hint` for this connector. */
  namespace: string;
  icon: LucideIcon;
  Body: ComponentType<{ orgId: string }>;
};

/** Add a connector by adding a descriptor here; the Connectors tab renders one ruled row per entry. */
export const CONNECTORS: readonly ConnectorDescriptor[] = [
  { id: GOOGLE_CONNECTOR_ID, namespace: "google", icon: HardDrive, Body: GoogleConnectionBody },
];
