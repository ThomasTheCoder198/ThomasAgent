import { cn } from "@/lib/cn";

/** First code point, not UTF-16 unit: slice(0, 1) would split a surrogate pair into a broken glyph. */
const initialOf = (name: string) => ([...name][0] ?? "").toUpperCase();

/** The org's initial in a roundel; decorative, the name always sits beside it. The caller picks the fill. */
export function OrgAvatar({ name, className }: { name: string; className?: string }) {
  return (
    <span
      aria-hidden
      className={cn("grid size-8 shrink-0 place-items-center rounded-full text-sm font-semibold", className)}
    >
      {initialOf(name)}
    </span>
  );
}
