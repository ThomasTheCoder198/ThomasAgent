import { cn } from "@/lib/cn";
import { initialOf } from "@/lib/format";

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
