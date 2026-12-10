"use client";

import { useMemo } from "react";
import { megabytes } from "@/lib/format";
import type { UsagePoint } from "@/lib/types";

/** A small area chart: no library, scales to the card width. */
export function DiskChart({ points, label }: { points: UsagePoint[]; label: string }) {
  const { path, area, last, max } = useMemo(() => {
    const w = 300;
    const h = 72;
    const values = points.map((p) => p.disk_used_mb);
    const max = Math.max(1, ...values) * 1.15;
    const xy = values.map((v, i) => [values.length === 1 ? w : (i / (values.length - 1)) * w, h - (v / max) * h] as const);
    const path = xy.map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)},${y.toFixed(1)}`).join(" ");
    return { path, area: `${path} L${w},${h} L0,${h} Z`, last: values.at(-1) ?? 0, max };
  }, [points]);
  if (points.length < 2) return null;
  return (
    <figure>
      <figcaption className="mb-2 flex items-baseline justify-between text-xs text-fg-faint">
        <span>{label}</span>
        <span className="font-semibold text-fg">{megabytes(last)}</span>
      </figcaption>
      <svg viewBox="0 0 300 72" preserveAspectRatio="none" className="h-18 w-full" role="img" aria-label={`${label}: ${megabytes(last)} / ${megabytes(max / 1.15)}`}>
        <defs>
          <linearGradient id="disk" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" stopColor="var(--color-ink-violet)" stopOpacity="0.35" />
            <stop offset="1" stopColor="var(--color-ink-violet)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path d={area} fill="url(#disk)" />
        <path d={path} fill="none" stroke="var(--color-ink-violet)" strokeWidth="2" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
      </svg>
    </figure>
  );
}
