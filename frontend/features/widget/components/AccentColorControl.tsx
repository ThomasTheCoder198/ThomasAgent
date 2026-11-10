"use client";

import { Check } from "lucide-react";
import { useTranslations } from "next-intl";

import type { FieldControlProps } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import { cn } from "@/lib/cn";

import { WIDGET_ACCENT_PATTERN } from "../contract";

/** Dark enough for a white check mark; the first is the app's own primary. */
export const ACCENT_PRESETS = ["#4f46e5", "#2f5d50", "#0369a1", "#b45309", "#be123c", "#334155"] as const;
/** The native picker needs a valid value even while the text field is empty or half typed. */
const PICKER_FALLBACK = ACCENT_PRESETS[0];

const ringFocus = "focus-within:ring-ring/40 focus-within:ring-[3px]";

type Props = {
  control: FieldControlProps;
  value: string;
  onChange: (accent: string) => void;
};

/** Hex text field (exact entry, validated by the form) and a swatch that opens the native colour picker, kept in sync. */
export function AccentColorControl({ control, value, onChange }: Props) {
  const t = useTranslations("widget");
  const accent = value.trim();
  const valid = WIDGET_ACCENT_PATTERN.test(accent);
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        <Input
          {...control}
          autoComplete="off"
          spellCheck={false}
          placeholder="#2f5d50"
          className="tabular max-w-48"
          value={value}
          onChange={(event) => onChange(event.target.value)}
        />
        <label
          className={cn(
            "border-input relative size-10 shrink-0 cursor-pointer rounded-sm border max-md:size-11",
            ringFocus,
          )}
          style={{ backgroundColor: valid ? accent : "transparent" }}
        >
          <span className="sr-only">{t("accentPicker")}</span>
          <input
            type="color"
            data-testid="accent-picker"
            value={valid ? accent.toLowerCase() : PICKER_FALLBACK}
            onChange={(event) => onChange(event.target.value)}
            className="absolute inset-0 size-full cursor-pointer opacity-0"
          />
        </label>
      </div>
      <div
        role="group"
        aria-label={t("accentPresets")}
        className="flex flex-wrap gap-x-1 gap-y-1 max-md:-ml-1"
      >
        {ACCENT_PRESETS.map((preset) => {
          const selected = valid && accent.toLowerCase() === preset;
          return (
            <button
              key={preset}
              type="button"
              aria-label={t("accentPreset", { color: preset })}
              aria-pressed={selected}
              onClick={() => onChange(preset)}
              className="group focus-visible:ring-ring/40 flex size-8 items-center justify-center rounded-full focus-visible:ring-[3px] focus-visible:outline-none max-md:size-11"
            >
              <span
                className="flex size-6 items-center justify-center rounded-full text-white"
                style={{ backgroundColor: preset }}
              >
                {selected && <Check aria-hidden className="size-3.5" strokeWidth={3} />}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
