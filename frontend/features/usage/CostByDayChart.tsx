"use client";

import { useLocale, useTranslations } from "next-intl";
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent,
  type RefObject,
} from "react";

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import { cn } from "@/lib/cn";
import { formatCost, formatTokens } from "@/lib/format";

import { barPath, barWidth, HALF, labelEvery, niceMax, ticksOf } from "./chart-geometry";
import { costLabel, NO_FIGURE } from "./cost-label";

export type DayPoint = {
  /** `YYYY-MM-DD`, UTC. */
  date: string;
  costUsd: number;
  calls: number;
  inputTokens: number;
  outputTokens: number;
};

type Props = {
  points: DayPoint[];
  unpricedCalls: number;
};

const HEIGHT = 208;
const MARGIN = { top: 20, right: 8, bottom: 28 } as const;
/** The y labels are mono at 11px: about this many pixels per character, which sizes the left margin to the longest. */
const Y_CHAR_PX = 6.6;
/** Before the first measurement (and in tests, which have no layout) the chart assumes a desktop column. */
const FALLBACK_WIDTH = 720;
const TIP_WIDTH = 176;
const TIP_GAP = 8;
const AXIS_FONT = "11px";
/** Space between a y label and the plot, and between an x label and the baseline's text row. */
const Y_LABEL_GAP = 8;
const X_LABEL_DROP = 16;
/** The peak's value sits this far above its bar; near the right edge it right-aligns so it is not clipped. */
const PEAK_LABEL_GAP = 6;
const PEAK_EDGE_PX = 48;

function useElementWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(FALLBACK_WIDTH);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const measure = () => setWidth(element.getBoundingClientRect().width || FALLBACK_WIDTH);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return [ref, width] as const;
}

function useDayLabel() {
  const locale = useLocale();
  return (date: string, style: "short" | "long") =>
    new Intl.DateTimeFormat(
      locale,
      style === "short"
        ? { day: "numeric", month: "numeric", timeZone: "UTC" }
        : { dateStyle: "medium", timeZone: "UTC" },
    ).format(new Date(`${date}T00:00:00Z`));
}

/** What a day cost, for the tooltip and the table: the value leads, the rest follows. */
function useDayCost(unpricedCalls: number) {
  const locale = useLocale();
  const t = useTranslations("common");
  return (point: DayPoint) => costLabel(point, unpricedCalls, locale, t("costUnknown"));
}

function Tooltip({ point, left, unpricedCalls }: { point: DayPoint; left: number; unpricedCalls: number }) {
  const t = useTranslations("usage");
  const locale = useLocale();
  const dayLabel = useDayLabel();
  const cost = useDayCost(unpricedCalls);
  return (
    <div
      data-slot="usage-tooltip"
      style={{ left, width: TIP_WIDTH }}
      className="bg-popover text-popover-foreground border-border shadow-lift pointer-events-none absolute top-0 z-10 rounded-sm border px-3 py-2"
    >
      <p className="tabular text-sm font-semibold">{cost(point)}</p>
      <p className="text-muted-foreground text-[0.8125rem]">{dayLabel(point.date, "long")}</p>
      <p className="text-muted-foreground tabular text-xs">
        {t("chartTip", { calls: point.calls })} · {formatTokens(point.inputTokens, locale)} /{" "}
        {formatTokens(point.outputTokens, locale)}
      </p>
    </div>
  );
}

/** The table behind the bars: every value a tooltip shows, for keyboard and screen-reader users. */
function DayTable({ points, unpricedCalls }: Props) {
  const t = useTranslations("usage");
  const locale = useLocale();
  const dayLabel = useDayLabel();
  const cost = useDayCost(unpricedCalls);
  return (
    <div className="sr-only">
      <Table aria-label={t("chartTable")}>
        <TableHeader>
          <TableRow>
            <TableHead>{t("colDay")}</TableHead>
            <TableHead>{t("colCost")}</TableHead>
            <TableHead>{t("colCalls")}</TableHead>
            <TableHead>{t("colTokens")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {points.map((point) => (
            <TableRow key={point.date}>
              <TableCell>{dayLabel(point.date, "long")}</TableCell>
              <TableCell>{cost(point)}</TableCell>
              <TableCell>{point.calls}</TableCell>
              <TableCell>
                {point.calls === 0
                  ? NO_FIGURE
                  : `${formatTokens(point.inputTokens, locale)} / ${formatTokens(point.outputTokens, locale)}`}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

/**
 * Which bar's tooltip is open. A mouse or pen hovers it open and out. A finger has no hover and `pointerleave` fires
 * as it lifts, so for touch a tap toggles the bar and it stays until a second tap, a tap outside the chart, or Escape.
 */
function useActiveBar(wrapper: RefObject<HTMLElement | null>) {
  const [active, setActive] = useState<number>();
  useEffect(() => {
    const clearOnOutsideTap = (event: PointerEvent) => {
      if (event.pointerType === "touch" && !wrapper.current?.contains(event.target as Node)) {
        setActive(undefined);
      }
    };
    const clearOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setActive(undefined);
    };
    document.addEventListener("pointerdown", clearOnOutsideTap);
    document.addEventListener("keydown", clearOnEscape);
    return () => {
      document.removeEventListener("pointerdown", clearOnOutsideTap);
      document.removeEventListener("keydown", clearOnEscape);
    };
  }, [wrapper]);
  return {
    active,
    // A finger's pointerenter comes right before its pointerdown (the toggle), so hover ignores touch.
    hover: (index: number, event: ReactPointerEvent<Element>) => {
      if (event.pointerType !== "touch") setActive(index);
    },
    press: (index: number, event: ReactPointerEvent<Element>) => {
      if (event.pointerType === "touch") setActive((current) => (current === index ? undefined : index));
    },
    leave: (event: ReactPointerEvent<Element>) => {
      if (event.pointerType !== "touch") setActive(undefined);
    },
  };
}

/**
 * Cost by UTC day as hand-drawn SVG bars: one ink-coloured series (so no legend), thin bars with a rounded data
 * end, hairline grid, the peak labelled at its tip, and a tooltip per bar. Days with no spend draw no bar but keep
 * their slot, so the axis is time. The bars are decoration for the table beside them (`aria-hidden`).
 */
export function CostByDayChart({ points, unpricedCalls }: Props) {
  const locale = useLocale();
  const dayLabel = useDayLabel();
  const [wrapper, width] = useElementWidth<HTMLDivElement>();
  const { active, hover, press, leave } = useActiveBar(wrapper);

  const top = niceMax(Math.max(...points.map((p) => p.costUsd), 0));
  const ticks = ticksOf(top);
  const left =
    Math.ceil(Math.max(...ticks.map((tick) => formatCost(tick, locale).length)) * Y_CHAR_PX) + Y_LABEL_GAP;
  const plotWidth = Math.max(width - left - MARGIN.right, 1);
  const plotHeight = HEIGHT - MARGIN.top - MARGIN.bottom;
  const slot = plotWidth / Math.max(points.length, 1);
  const yOf = (value: number) => MARGIN.top + plotHeight - (value / top) * plotHeight;
  const bar = barWidth(slot);
  const every = labelEvery(slot);
  const peak = points.reduce(
    (best, p, index) => (p.costUsd > (points[best]?.costUsd ?? 0) ? index : best),
    0,
  );
  const centerOf = (index: number) => left + slot * index + slot / HALF;
  const activePoint = active === undefined ? undefined : points[active];
  const tipLeft = Math.min(
    Math.max(centerOf(active ?? 0) - TIP_WIDTH / HALF, 0),
    Math.max(width - TIP_WIDTH - TIP_GAP, 0),
  );

  return (
    <div ref={wrapper} className="relative" onPointerLeave={leave}>
      <svg width={width} height={HEIGHT} aria-hidden className="block" fontSize={AXIS_FONT}>
        {ticks.map((tick) => (
          <g key={tick}>
            <line
              x1={left}
              x2={width - MARGIN.right}
              y1={yOf(tick)}
              y2={yOf(tick)}
              className="stroke-border"
              strokeWidth={1}
            />
            <text
              x={left - Y_LABEL_GAP}
              y={yOf(tick)}
              textAnchor="end"
              dominantBaseline="middle"
              className="fill-muted-foreground tabular"
            >
              {formatCost(tick, locale)}
            </text>
          </g>
        ))}
        {points.map((point, index) => {
          const height = (point.costUsd / top) * plotHeight;
          return (
            <g key={point.date}>
              {point.costUsd > 0 && (
                <path
                  data-slot="cost-bar"
                  d={barPath(centerOf(index) - bar / HALF, yOf(point.costUsd), bar, height)}
                  className={cn(
                    "transition-colors duration-150",
                    active === index ? "fill-primary" : "fill-foreground",
                  )}
                />
              )}
              {index % every === 0 && (
                <text
                  x={centerOf(index)}
                  y={HEIGHT - MARGIN.bottom + X_LABEL_DROP}
                  textAnchor="middle"
                  className="fill-muted-foreground tabular"
                >
                  {dayLabel(point.date, "short")}
                </text>
              )}
              {/* The hit area is the whole slot, not the painted bar: a hairline bar is no target. */}
              <rect
                x={left + slot * index}
                y={MARGIN.top}
                width={slot}
                height={plotHeight}
                fill="transparent"
                onPointerEnter={(event) => hover(index, event)}
                onPointerDown={(event) => press(index, event)}
              />
            </g>
          );
        })}
        {points[peak] && points[peak].costUsd > 0 && (
          <text
            x={centerOf(peak)}
            y={yOf(points[peak].costUsd) - PEAK_LABEL_GAP}
            textAnchor={centerOf(peak) > width - PEAK_EDGE_PX ? "end" : "middle"}
            className="fill-foreground tabular font-medium"
          >
            {formatCost(points[peak].costUsd, locale)}
          </text>
        )}
      </svg>
      {activePoint && <Tooltip point={activePoint} left={tipLeft} unpricedCalls={unpricedCalls} />}
      <DayTable points={points} unpricedCalls={unpricedCalls} />
    </div>
  );
}
