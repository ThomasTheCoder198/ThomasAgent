import { useLocale, useTranslations } from "next-intl";

import { barPath, barWidth, HALF, labelEvery, niceMax, ticksOf } from "@/components/chart/geometry";
import { ChartGrid, ChartTooltip } from "@/components/chart/primitives";
import { useActiveBar } from "@/components/chart/useActiveBar";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import { useElementWidth } from "@/hooks/useElementWidth";
import type { WidgetOf } from "./schema";

const HEIGHT = 208;
const MARGIN = { top: 20, left: 56, right: 8, bottom: 40 } as const;
const LABEL_GAP = 8;
const LABEL_DROP = 16;
const TIP_WIDTH = 176;
const AXIS_FONT = "11px";
const SERIES_OPACITY_STEP = 0.2;
const MIN_SERIES_OPACITY = 0.35;
const LINE_WIDTH = 2;
const DASH_LENGTH = 4;
const LABEL_CHARACTERS = 8;

export function ChartWidget({ widget }: { widget: WidgetOf<"chart"> }) {
  const locale = useLocale();
  const [wrapper, width] = useElementWidth<HTMLDivElement>();
  const { active, hover, press, leave } = useActiveBar(wrapper);
  const values = widget.series.flatMap((series) => series.values);
  // Normalize first so even finite numbers near Number.MAX_VALUE cannot overflow SVG geometry.
  const magnitude = Math.max(...values.map(Math.abs), 1);
  const upper = niceMax(Math.max(...values.map((value) => value / magnitude), 0));
  const lower = -niceMax(Math.max(...values.map((value) => -value / magnitude), 0));
  const min = values.some((value) => value < 0) ? lower : 0;
  const plotHeight = HEIGHT - MARGIN.top - MARGIN.bottom;
  const plotWidth = Math.max(1, width - MARGIN.left - MARGIN.right);
  const slot = plotWidth / widget.x.length;
  const yOf = (value: number) => MARGIN.top + ((upper - value) / (upper - min)) * plotHeight;
  const xOf = (index: number) => MARGIN.left + slot * (index + 1 / HALF);
  const format = (value: number) => new Intl.NumberFormat(locale, { notation: "compact" }).format(value);
  const every = labelEvery(slot);
  const barSlot = slot / widget.series.length;
  const bar = barWidth(barSlot);
  const tipWidth = Math.min(TIP_WIDTH, width);
  const activeIndex = active !== undefined && active < widget.x.length ? active : undefined;
  return (
    <div>
      <div ref={wrapper} className="relative min-w-0" onPointerLeave={leave}>
        <svg width={width} height={HEIGHT} aria-hidden className="block max-w-full" fontSize={AXIS_FONT}>
          <ChartGrid
            ticks={ticksOf(upper - min).map((tick) => tick + min)}
            left={MARGIN.left}
            right={width - MARGIN.right}
            labelGap={LABEL_GAP}
            yOf={yOf}
            label={(tick) => format(tick * magnitude)}
          />
          {widget.series.map((series, seriesIndex) => (
            <g
              key={seriesIndex}
              opacity={Math.max(MIN_SERIES_OPACITY, 1 - seriesIndex * SERIES_OPACITY_STEP)}
            >
              {widget.kind === "line" ? (
                <>
                  <polyline
                    points={series.values
                      .map((value, index) => `${xOf(index)},${yOf(value / magnitude)}`)
                      .join(" ")}
                    fill="none"
                    className="stroke-foreground"
                    strokeWidth={LINE_WIDTH}
                    strokeDasharray={seriesIndex ? `${DASH_LENGTH * seriesIndex} ${DASH_LENGTH}` : undefined}
                  />
                  {series.values.map((value, index) => (
                    <circle
                      key={index}
                      cx={xOf(index)}
                      cy={yOf(value / magnitude)}
                      r={LINE_WIDTH}
                      className="fill-foreground"
                    />
                  ))}
                </>
              ) : (
                series.values.map((value, index) => {
                  const y = yOf(value / magnitude);
                  const baseline = yOf(0);
                  return (
                    <path
                      key={index}
                      d={barPath(
                        MARGIN.left + slot * index + barSlot * (seriesIndex + 1 / HALF) - bar / HALF,
                        Math.min(y, baseline),
                        bar,
                        Math.abs(y - baseline),
                      )}
                      className={activeIndex === index ? "fill-primary" : "fill-foreground"}
                    />
                  );
                })
              )}
            </g>
          ))}
          {widget.x.map((label, index) => (
            <g key={index}>
              {index % every === 0 && (
                <text
                  x={xOf(index)}
                  y={HEIGHT - MARGIN.bottom + LABEL_DROP}
                  textAnchor="middle"
                  className="fill-muted-foreground tabular"
                >
                  {label.length > LABEL_CHARACTERS ? `${label.slice(0, LABEL_CHARACTERS)}…` : label}
                </text>
              )}
              <rect
                x={MARGIN.left + slot * index}
                y={MARGIN.top}
                width={slot}
                height={plotHeight}
                fill="transparent"
                onPointerEnter={(event) => hover(index, event)}
                onPointerDown={(event) => press(index, event)}
              />
            </g>
          ))}
        </svg>
        {activeIndex !== undefined && (
          <ChartTooltip
            left={Math.max(0, Math.min(xOf(activeIndex) - tipWidth / HALF, width - tipWidth))}
            width={tipWidth}
          >
            <p className="text-sm break-words">{widget.x[activeIndex]}</p>
            {widget.series.map((series, index) => (
              <p key={index} className="tabular text-xs break-words">
                {series.name}: {format(series.values[activeIndex] ?? 0)}
              </p>
            ))}
          </ChartTooltip>
        )}
      </div>
      <ChartData widget={widget} />
    </div>
  );
}

function ChartData({ widget }: { widget: WidgetOf<"chart"> }) {
  const t = useTranslations("chat.widgets");
  const locale = useLocale();
  return (
    <details className="text-muted-foreground text-xs">
      <summary className="focus-visible:outline-ring flex min-h-11 cursor-pointer items-center md:min-h-0">
        {t("chartData")}
      </summary>
      <Table aria-label={t("chartData")}>
        <TableHeader>
          <TableRow>
            <TableHead>{t("category")}</TableHead>
            {widget.series.map((series, index) => (
              <TableHead key={index}>{series.name}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {widget.x.map((label, index) => (
            <TableRow key={index}>
              <TableCell className="break-words">{label}</TableCell>
              {widget.series.map((series, seriesIndex) => (
                <TableCell key={seriesIndex} className="tabular">
                  {new Intl.NumberFormat(locale).format(series.values[index] ?? 0)}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </details>
  );
}
