"use client";

import { useTranslations } from "next-intl";

import { SettingsSection } from "@/components/ui/SettingsSection";

import { CONNECTORS, type ConnectorDescriptor } from "./registry";

function ConnectorRow({
  connector,
  orgId,
  index,
}: {
  connector: ConnectorDescriptor;
  orgId: string;
  index: number;
}) {
  const t = useTranslations(connector.namespace);
  const Icon = connector.icon;
  return (
    <SettingsSection
      alignControl
      id={connector.id}
      index={index}
      title={
        <span className="flex items-center gap-2">
          <Icon aria-hidden className="text-muted-foreground size-4 shrink-0" />
          {t("title")}
        </span>
      }
      hint={t("hint")}
    >
      <connector.Body orgId={orgId} />
    </SettingsSection>
  );
}

/** The org's connectors as a ruled list (hairlines and type, no cards), one row per registry entry. */
export function ConnectorsList({ orgId }: { orgId: string }) {
  const t = useTranslations("kb");
  return (
    <div role="group" aria-label={t("connectorsLabel")} data-testid="connectors-list">
      {CONNECTORS.map((connector, index) => (
        <ConnectorRow key={connector.id} connector={connector} orgId={orgId} index={index} />
      ))}
    </div>
  );
}
