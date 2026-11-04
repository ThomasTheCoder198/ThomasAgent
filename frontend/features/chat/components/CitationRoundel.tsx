import { lineBg, onLine, type Line } from "@/components/lines";
import { cn } from "@/lib/cn";

type Props = {
  n: number;
  label: string;
  line?: Line;
  selected?: boolean;
  /** O4: the citation check doubts the claim this roundel backs; flagged, never hidden. */
  flagged?: boolean;
  flagLabel?: string;
  onSelect?: (n: number) => void;
  /** `inline` is the 16px chip that follows a sentence in the answer; `roundel` is the 20px disc. */
  size?: "roundel" | "inline";
  className?: string;
};

const sizeClass = {
  roundel: "size-5 text-[0.6875rem]",
  inline: "h-4 min-w-4 rounded-full px-1 text-[0.625rem]",
} as const;

/** A numbered roundel or chip in its source line's colour; selecting it opens the exact cited block. */
export function CitationRoundel({
  n,
  label,
  line = "kb",
  selected = false,
  flagged = false,
  flagLabel,
  onSelect,
  size = "roundel",
  className,
}: Props) {
  const spoken = flagged && flagLabel ? `${label}. ${flagLabel}` : label;
  const look = cn(
    "tabular inline-grid place-items-center rounded-full leading-none font-semibold",
    sizeClass[size],
    lineBg[line],
    onLine[line],
    // A selected ring (aria-pressed, primary) replaces this one; the warning then lives in the label alone.
    flagged && "ring-warning ring-offset-background ring-2 ring-offset-1",
    className,
  );
  if (!onSelect) {
    return (
      <span className={look} aria-label={spoken}>
        {n}
      </span>
    );
  }
  return (
    <button
      type="button"
      aria-label={spoken}
      aria-pressed={selected}
      onClick={() => onSelect(n)}
      className={cn(
        look,
        // The glyph stays small; below md an invisible halo brings the hit area to the 44px touch floor.
        "ease-out-expo aria-pressed:ring-primary/35 focus-visible:ring-ring/40 relative transition-transform duration-200 hover:scale-110 focus-visible:scale-110 focus-visible:ring-[3px] focus-visible:outline-none aria-pressed:ring-[3px] max-md:after:absolute max-md:after:content-['']",
        size === "inline"
          ? "ml-0.5 max-md:after:-inset-3.5"
          : "mx-0.5 -translate-y-px align-middle max-md:after:-inset-3",
      )}
    >
      {n}
    </button>
  );
}
