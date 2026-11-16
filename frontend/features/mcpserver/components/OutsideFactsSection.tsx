import { useTranslations } from "next-intl";

import { SettingsSection } from "@/components/ui/SettingsSection";

const FACTS = ["factCitations", "factTools", "factRetention"] as const;

/** What an outside caller gets back: three short facts, no controls. */
export function OutsideFactsSection({ index }: { index?: number }) {
  const t = useTranslations("mcpServer");
  return (
    <SettingsSection index={index} title={t("outsideTitle")}>
      <ul className="flex max-w-2xl list-disc flex-col gap-1 pl-5 text-sm leading-relaxed">
        {FACTS.map((fact) => (
          <li key={fact}>{t(fact)}</li>
        ))}
      </ul>
    </SettingsSection>
  );
}
