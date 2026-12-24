import type { ReactNode } from "react";

export function ChartTooltip({
  left,
  width,
  children,
}: {
  left: number;
  width: number;
  children: ReactNode;
}) {
  return (
    <div
      data-slot="usage-tooltip"
      style={{ left, width }}
      className="bg-popover text-popover-foreground border-border shadow-lift pointer-events-none absolute top-0 z-10 rounded-sm border px-3 py-2"
    >
      {children}
    </div>
  );
}

export function ChartGrid({
  ticks,
  left,
  right,
  labelGap,
  yOf,
  label,
}: {
  ticks: number[];
  left: number;
  right: number;
  labelGap: number;
  yOf: (value: number) => number;
  label: (value: number) => string;
}) {
  return ticks.map((tick, index) => (
    <g key={index}>
      <line x1={left} x2={right} y1={yOf(tick)} y2={yOf(tick)} className="stroke-border" strokeWidth={1} />
      <text
        x={left - labelGap}
        y={yOf(tick)}
        textAnchor="end"
        dominantBaseline="middle"
        className="fill-muted-foreground tabular"
      >
        {label(tick)}
      </text>
    </g>
  ));
}
