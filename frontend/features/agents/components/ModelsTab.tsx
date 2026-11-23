"use client";

import { useTranslations } from "next-intl";
import { useState } from "react";

import { Field } from "@/components/ui/Field";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { SegmentedChoice } from "@/components/ui/SegmentedChoice";
import { SettingsSection } from "@/components/ui/SettingsSection";
import type { Loaded } from "@/lib/api/loaded";
import type { Model } from "@/features/registry/types";
import type { OrgModelRole } from "@/lib/core/types";

import { ModelCombobox } from "@/features/settings/components/ModelCombobox";

import { ATTACHMENT_POLICIES, agentRoles, type AgentRole, type AttachmentPolicy } from "../contract";
import { INHERIT_VALUE, withOverride } from "../model-choice";
import type { TabProps } from "./tabs";

const roleKeys = {
  "chat.default": { label: "roleChatDefault", hint: "roleChatDefaultHint" },
  "chat.fast": { label: "roleChatFast", hint: "roleChatFastHint" },
  vision: { label: "roleVision", hint: "roleVisionHint" },
} as const;
const policyKeys = {
  auto: { label: "attachmentPolicyAuto", hint: "attachmentPolicyAutoHint" },
  native_when_supported: { label: "attachmentPolicyNative", hint: "attachmentPolicyNativeHint" },
  always_extract: { label: "attachmentPolicyExtract", hint: "attachmentPolicyExtractHint" },
} as const satisfies Record<AttachmentPolicy, { label: string; hint: string }>;
type Props = TabProps & { models: Loaded<Model[]>; roles: Loaded<OrgModelRole[]> };
/** Provider names are not loaded on this page; the picker then shows each model's ref alone. */
const NO_PROVIDER_NAMES: Readonly<Record<string, string>> = {};

type RoleProps = Pick<TabProps, "draft" | "update"> & {
  role: AgentRole;
  index: number;
  models: Model[];
  roles: OrgModelRole[];
};

/** One role: inherit the platform/org model, or pick an own model from the same paged, searchable list as Settings. */
function RoleOverride({ role, index, models, roles, draft, update }: RoleProps) {
  const t = useTranslations("agents");
  const keys = roleKeys[role];
  const override = draft.overrides[role];
  const [wantsOwn, setWantsOwn] = useState(override !== undefined);
  const own = override !== undefined || wantsOwn;
  const inheritedRole = roles.find((r) => r.role === role);
  const platformModel = models.find((m) => m.id === inheritedRole?.effectiveModelId);
  const inheritKey = inheritedRole?.source === "org" ? "inheritOrg" : "inherit";
  const options = [
    { value: "inherit" as const, label: t("modelsInheritOption") },
    { value: "own" as const, label: t("modelsOwnOption") },
  ];
  return (
    <SettingsSection index={index} title={t(keys.label)} hint={t(keys.hint)}>
      <div className="flex max-w-xl flex-col gap-3">
        <SegmentedChoice
          legend={t(keys.label)}
          hideLegend
          value={own ? "own" : "inherit"}
          options={options}
          onChange={(next) => {
            setWantsOwn(next === "own");
            if (next === "inherit") update({ overrides: withOverride(draft.overrides, role, INHERIT_VALUE) });
          }}
          className="self-start"
        />
        {own ? (
          <Field label={t(keys.label)} hideLabel>
            {(control) => (
              <ModelCombobox
                control={control}
                role={role}
                providerId={undefined}
                providerNames={NO_PROVIDER_NAMES}
                models={models}
                value={override}
                onChange={(id) => update({ overrides: withOverride(draft.overrides, role, id) })}
                placeholder={t("modelsPick")}
                roleLabel={t(keys.label)}
              />
            )}
          </Field>
        ) : (
          <p className="text-muted-foreground text-sm">
            {platformModel ? t(inheritKey, { model: platformModel.displayName }) : t("inheritNone")}
          </p>
        )}
      </div>
    </SettingsSection>
  );
}

/** How the Agent reads images attached to a chat: three fixed options, each with its explanation under the control. */
function AttachmentPolicySection({
  draft,
  update,
  index,
}: Pick<TabProps, "draft" | "update"> & { index: number }) {
  const t = useTranslations("agents");
  const options = ATTACHMENT_POLICIES.map((value) => ({ value, label: t(policyKeys[value].label) }));
  return (
    <SettingsSection index={index} title={t("attachmentPolicyTitle")} hint={t("attachmentPolicyHint")}>
      <div className="flex max-w-xl flex-col gap-3">
        <SegmentedChoice
          legend={t("attachmentPolicyTitle")}
          hideLegend
          value={draft.attachmentPolicy}
          options={options}
          onChange={(next) => update({ attachmentPolicy: next })}
          className="self-start"
        />
        <p className="text-muted-foreground text-sm">{t(policyKeys[draft.attachmentPolicy].hint)}</p>
      </div>
    </SettingsSection>
  );
}

export function ModelsTab({ draft, update, models: loadedModels, roles: loadedRoles }: Props) {
  const t = useTranslations("agents");
  if (!loadedModels.ok || !loadedRoles.ok) {
    const detail = !loadedModels.ok
      ? loadedModels.message
      : !loadedRoles.ok
        ? loadedRoles.message
        : undefined;
    return <InlineAlert title={t("modelsLoadFailed")} detail={detail} />;
  }
  return (
    <>
      <p className="text-muted-foreground max-w-copy text-sm">{t("modelsHint")}</p>
      {agentRoles.map((role, index) => (
        <RoleOverride
          key={role}
          role={role}
          index={index + 1}
          models={loadedModels.data}
          roles={loadedRoles.data}
          draft={draft}
          update={update}
        />
      ))}
      <AttachmentPolicySection draft={draft} update={update} index={agentRoles.length + 1} />
    </>
  );
}
