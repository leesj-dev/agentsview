// Pure view logic for a limit's history: which value a bar shows, where the
// window resets fall and how a window reads in the list under the chart.

import type { LimitHistorySlot, LimitHistoryWindow } from "../../api/generated/index.js";
import {
  bucketRange,
  formatMetric,
  metricValue,
  niceAxis,
  type Axis,
  type Metric,
} from "./tokens.js";

export type HistoryMetric = "percent" | Metric;

/**
 * Below this percentage a window has no cost per 1%: providers report whole
 * percents, so rounding alone would swing the result too far.
 */
export const MIN_RATE_PERCENT = 5;

/** Windows of six days or longer are drawn in half days, shorter ones in hours. */
const WEEKLY_WINDOW_SECONDS = 6 * 24 * 3600;

export function isWeekly(windowSeconds: number): boolean {
  return windowSeconds >= WEEKLY_WINDOW_SECONDS;
}

/** What a slot's bar shows, or undefined when nothing was read or recorded. */
export function slotValue(slot: LimitHistorySlot, metric: HistoryMetric): number | undefined {
  if (metric === "percent") return slot.percent;
  return slot.usage ? metricValue(slot.usage, metric) : undefined;
}

export function formatHistoryValue(value: number, metric: HistoryMetric): string {
  return metric === "percent" ? `${Math.round(value)}%` : formatMetric(value, metric);
}

export function historyAxis(slots: LimitHistorySlot[], metric: HistoryMetric): Axis {
  const max = Math.max(0, ...slots.map((slot) => slotValue(slot, metric) ?? 0));
  if (metric === "percent" && max <= 100) return { top: 100, ticks: [100, 50, 0] };
  return niceAxis(max, metric === "tokens" ? 1_000_000 : 1);
}

function day(start: string): string {
  return bucketRange(start, undefined, "day");
}

/** "Dec 22, 12:00 – 24:00" */
export function slotLabel(slot: LimitHistorySlot): string {
  return `${day(slot.start)}, ${bucketRange(slot.start, slot.end, "hour")}`;
}

/** Five labels under the chart: dates for weekly windows, else clock times. */
export function historyXLabels(slots: LimitHistorySlot[], weekly: boolean): string[] {
  if (slots.length === 0) return [];
  return [0, 1, 2, 3, 4].map((i) => {
    const start = slots[Math.round((i * (slots.length - 1)) / 4)]!.start;
    return weekly ? day(start) : start.slice(11, 16);
  });
}

/** Where windows start inside the chart, as percents of its width. */
export function resetMarks(slots: LimitHistorySlot[], windows: LimitHistoryWindow[]): number[] {
  if (slots.length === 0) return [];
  const from = Date.parse(slots[0]!.start);
  const to = Date.parse(slots.at(-1)!.end);
  return windows
    .filter((window) => window.start !== undefined)
    .map((window) => ((Date.parse(window.start!) - from) / (to - from)) * 100)
    .filter((at) => at > 0 && at < 100);
}

/**
 * The span of windows[index]: "Dec 14 – Dec 21", or "Dec 22, 09:00 – 14:00"
 * for a short window. A window cut short by an early reset ends where the
 * next one starts; one without a known start reads as its last reading's day.
 */
export function windowLabel(windows: LimitHistoryWindow[], index: number, weekly: boolean): string {
  const window = windows[index]!;
  if (window.start === undefined || window.resets_at === undefined) return day(window.read_at);
  const next = windows[index + 1]?.start;
  const end =
    next !== undefined && Date.parse(next) < Date.parse(window.resets_at) ? next : window.resets_at;
  if (weekly) return `${day(window.start)} – ${day(end)}`;
  return `${day(window.start)}, ${bucketRange(window.start, end, "hour")}`;
}

/** Estimated cost of 1% of the limit in a window. */
export function costPerPercent(window: LimitHistoryWindow): number | undefined {
  if (window.usage === undefined || window.percent < MIN_RATE_PERCENT) return undefined;
  return window.usage.cost / window.percent;
}
