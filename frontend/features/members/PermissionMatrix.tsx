"use client";

import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import { Checkbox } from "@/components/ui/Checkbox";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/Tooltip";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import {
  PERMISSION_ACTIONS,
  PRESETS,
  type PermissionAction,
  type PermissionCode,
  type PermissionGroup,
} from "@/lib/permissions/catalog.gen";

import {
  GROUPS,
  cellCode,
  lockOf,
  presetAllowed,
  presetFor,
  presetSet,
  shown,
  toggle,
  type Chosen,
  type Held,
  type Lock,
} from "./matrix";

/** Group name, then one 3.5rem column per action; below md each group is a row of labelled toggles instead. */
const ROW_GRID = "md:grid md:grid-cols-[minmax(0,1fr)_repeat(5,3.5rem)] md:items-center";

type Props = {
  value: Chosen;
  onChange: (next: Chosen) => void;
  /** The actor's own set; null for the platform admin (5.4). Cells outside it are locked. */
  held: Held;
  disabled?: boolean;
};

const labelOf = (key: PermissionAction, locale: Locale) =>
  PERMISSION_ACTIONS.find((a) => a.key === key)?.label[locale] ?? key;

const nameOf = (code: PermissionCode, locale: Locale) => {
  const [group, action] = code.split(".");
  const found = GROUPS.find((g) => g.key === group);
  return `${found?.label[locale] ?? group} · ${labelOf(action as PermissionAction, locale)}`;
};

function useLockText() {
  const t = useTranslations("members");
  const locale = useLocale() as Locale;
  return (lock: Lock) =>
    lock.kind === "notHeld" ? t("lockNotHeld") : t("lockRequired", { by: nameOf(lock.by, locale) });
}

type CellProps = {
  group: PermissionGroup;
  action: PermissionAction;
  on: boolean;
  lock: Lock | null;
  disabled?: boolean;
  onToggle: (on: boolean) => void;
};

/** A locked cell stays focusable (aria-disabled, not `disabled`) so the tooltip opens for the keyboard as well. */
function Cell({ group, action, on, lock, disabled, onToggle }: CellProps) {
  const locale = useLocale() as Locale;
  const lockText = useLockText();
  const reason = lock ? lockText(lock) : undefined;
  const actionLabel = labelOf(action, locale);
  const box = (
    <Checkbox
      checked={on}
      disabled={disabled}
      aria-disabled={lock ? true : undefined}
      aria-label={`${group.label[locale]}: ${actionLabel}`}
      aria-description={reason}
      data-locked={lock ? lock.kind : undefined}
      onCheckedChange={(next) => onToggle(next === true)}
      className={cn(lock && "opacity-50")}
    />
  );
  return (
    <span className="flex items-center justify-center max-md:min-h-11 max-md:min-w-11 max-md:flex-col max-md:gap-0.5">
      {reason ? (
        <Tooltip>
          <TooltipTrigger asChild>{box}</TooltipTrigger>
          <TooltipContent>{reason}</TooltipContent>
        </Tooltip>
      ) : (
        box
      )}
      <span aria-hidden className="text-muted-foreground text-xs md:hidden">
        {actionLabel}
      </span>
    </span>
  );
}

function Dash() {
  return (
    <span aria-hidden className="text-muted-foreground hidden text-center md:block">
      —
    </span>
  );
}

type RowProps = Omit<Props, "onChange"> & {
  group: PermissionGroup;
  onToggle: (code: PermissionCode, on: boolean) => void;
};

function GroupRow({ group, value, held, disabled, onToggle }: RowProps) {
  const locale = useLocale() as Locale;
  const on = shown(value);
  return (
    <div
      role="group"
      aria-label={group.label[locale]}
      className={cn("border-divider border-b py-3", ROW_GRID)}
    >
      <div className="min-w-0 max-md:mb-1">
        <p className="font-medium">{group.label[locale]}</p>
        <p className="text-muted-foreground text-caption hidden leading-snug md:block">
          {group.description[locale]}
        </p>
      </div>
      <div className="contents max-md:flex max-md:flex-wrap max-md:gap-x-2">
        {PERMISSION_ACTIONS.map(({ key }) => {
          const code = cellCode(group, key);
          if (!code) return <Dash key={key} />;
          return (
            <Cell
              key={key}
              group={group}
              action={key}
              on={on.has(code)}
              lock={lockOf(code, value, held)}
              disabled={disabled}
              onToggle={(next) => onToggle(code, next)}
            />
          );
        })}
      </div>
    </div>
  );
}

function ColumnHeads() {
  const locale = useLocale() as Locale;
  return (
    <div
      aria-hidden
      className={cn("text-muted-foreground text-caption border-divider hidden border-b pb-2", ROW_GRID)}
    >
      <span />
      {PERMISSION_ACTIONS.map((action) => (
        <span key={action.key} className="text-center">
          {action.label[locale]}
        </span>
      ))}
    </div>
  );
}

function PresetBar({ value, onChange, held, disabled }: Props) {
  const t = useTranslations("members");
  const locale = useLocale() as Locale;
  const current = presetFor([...shown(value)]);
  return (
    <div role="group" aria-label={t("presets")} className="flex flex-wrap gap-2">
      {PRESETS.map((preset) => {
        const allowed = presetAllowed(preset, held);
        const button = (
          <Button
            variant="outline"
            size="sm"
            aria-pressed={current?.key === preset.key}
            aria-disabled={!allowed || undefined}
            disabled={disabled}
            data-state={current?.key === preset.key ? "on" : "off"}
            className="aria-pressed:bg-accent aria-pressed:border-foreground aria-disabled:opacity-50"
            onClick={() => allowed && onChange(presetSet(preset))}
          >
            {preset.label[locale]}
          </Button>
        );
        return allowed ? (
          <span key={preset.key}>{button}</span>
        ) : (
          <Tooltip key={preset.key}>
            <TooltipTrigger asChild>{button}</TooltipTrigger>
            <TooltipContent>{t("presetNotHeld")}</TooltipContent>
          </Tooltip>
        );
      })}
    </div>
  );
}

/**
 * Groups as rows, actions as columns from md; below md each group is a row of labelled toggles (one DOM tree, so no
 * duplicated controls). Ticking a non-read action ticks what it needs and locks those cells; cells outside the
 * actor's own set are locked with the reason in a tooltip (spec 5.3, 5.4).
 */
export function PermissionMatrix(props: Props) {
  const { value, onChange, held } = props;
  return (
    <TooltipProvider>
      <div className="flex flex-col gap-3">
        <PresetBar {...props} />
        <div>
          <ColumnHeads />
          {GROUPS.map((group) => (
            <GroupRow
              key={group.key}
              {...props}
              group={group}
              onToggle={(code, on) => onChange(toggle(value, code, on, held))}
            />
          ))}
        </div>
      </div>
    </TooltipProvider>
  );
}
