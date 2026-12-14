// Pure view logic for the agentsmeter Tokens tab: number formatting, chart
// scales, model grouping and bucket labels over the usage series API.

import { modelColor, modelColorMeta, modelName } from "./model-name.js";
import type {
  UsageSeriesAgent,
  UsageSeriesBucket,
  UsageSeriesModel,
} from "../../api/generated/index.js";

export type Metric = "tokens" | "cost";
export type Period = "24h" | "7d" | "30d";

/** The amount of a series row in the metric being shown. */
export function metricValue(row: { tokens: number; cost: number }, metric: Metric): number {
  return metric === "cost" ? row.cost : row.tokens;
}

function trimmed(value: number, digits: number): string {
  return String(Number(value.toFixed(digits)));
}

/** 38400000 reads 38.4M, 150000 reads 150K, 842 stays 842. */
export function formatTokens(tokens: number): string {
  const abs = Math.abs(tokens);
  if (abs >= 999_950_000) return `${(tokens / 1e9).toFixed(2)}B`;
  if (abs >= 999_500) return `${(tokens / 1e6).toFixed(1)}M`;
  if (abs >= 1000) return `${Math.round(tokens / 1000)}K`;
  return String(Math.round(tokens));
}

/** 41.2 reads $41.20; a positive amount under half a cent reads <$0.01. */
export function formatCost(cost: number): string {
  if (cost > 0 && cost < 0.005) return "<$0.01";
  return "$" + cost.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

export function formatMetric(value: number, metric: Metric): string {
  return metric === "cost" ? formatCost(value) : formatTokens(value);
}

/**
 * The big number split into its large part and the smaller suffix drawn
 * beside it: 38.4M reads {38.4, M}, $41.20 reads {$41, .20}.
 */
export function splitBigNumber(value: number, metric: Metric): { value: string; unit: string } {
  const text = formatMetric(value, metric);
  if (metric === "cost") {
    const dot = text.lastIndexOf(".");
    return dot === -1
      ? { value: text, unit: "" }
      : { value: text.slice(0, dot), unit: text.slice(dot) };
  }
  const match = /^(-?[\d.]+)([A-Z]?)$/.exec(text);
  return match ? { value: match[1]!, unit: match[2]! } : { value: text, unit: "" };
}

/** Share of a total as 45.6%, with <0.1% for a nonzero share that rounds to 0. */
export function formatShare(part: number, total: number): string {
  if (total <= 0 || part <= 0) return "0%";
  const percent = (part / total) * 100;
  return percent < 0.05 ? "<0.1%" : `${percent.toFixed(1)}%`;
}

export interface Axis {
  /** Value at the top of the chart. */
  top: number;
  /** Ticks from the top down to zero. */
  ticks: number[];
}

const AXIS_STEPS = [1, 1.5, 2, 2.5, 4, 5, 10];

/**
 * A chart axis with 3 to 5 intervals whose top holds the largest bar,
 * picking the tightest round ceiling. Without data it shows `emptyStep`
 * per step (3 steps) so the axis still reads.
 */
export function niceAxis(max: number, emptyStep: number): Axis {
  if (max <= 0) {
    return { top: emptyStep * 3, ticks: [emptyStep * 3, emptyStep * 2, emptyStep, 0] };
  }
  let bestStep = emptyStep;
  let bestCount = 3;
  let bestTop = Number.POSITIVE_INFINITY;
  for (const count of [3, 4, 5]) {
    const raw = max / count;
    const magnitude = 10 ** Math.floor(Math.log10(raw));
    const normalized = raw / magnitude;
    const pick = AXIS_STEPS.find((candidate) => candidate >= normalized - 1e-9) ?? 10;
    const step = pick * magnitude;
    const top = step * count;
    if (top < bestTop - 1e-9) {
      bestTop = top;
      bestStep = step;
      bestCount = count;
    }
  }
  const ticks: number[] = [];
  for (let i = bestCount; i >= 0; i--) {
    ticks.push(bestStep * i);
  }
  return { top: bestTop, ticks };
}

/** Axis tick text: 12M, 500K, 0 or $12, $0.50. */
export function formatAxisTick(value: number, metric: Metric): string {
  if (value === 0) return metric === "cost" ? "$0" : "0";
  if (metric === "cost") {
    return "$" + (Number.isInteger(value) ? String(value) : value.toFixed(2));
  }
  if (value >= 1e9) return `${trimmed(value / 1e9, 2)}B`;
  if (value >= 1e6) return `${trimmed(value / 1e6, 1)}M`;
  if (value >= 1e3) return `${trimmed(value / 1e3, 1)}K`;
  return String(value);
}

/** Linearly interpolated percentile (0..1) over positive values. */
export function percentile(values: readonly number[], p: number): number {
  const positive = values.filter((v) => v > 0).sort((a, b) => a - b);
  if (positive.length === 0) return 0;
  if (positive.length === 1) return positive[0]!;
  const clamped = Math.max(0, Math.min(1, p));
  const idx = clamped * (positive.length - 1);
  const lo = Math.floor(idx);
  const hi = Math.ceil(idx);
  const t = idx - lo;
  return positive[lo]! + t * (positive[hi]! - positive[lo]!);
}

/**
 * Target value for niceAxis in focused-day mode: keeps the baseline `baseTop`
 * for typical days, scales up when `dayMax > baseTop`, and scales down when
 * `0 < dayMax <= baseTop * lowRatio`.
 */
export function focusAxisTarget(dayMax: number, baseTop: number, lowRatio = 0.2): number {
  if (baseTop <= 0) return dayMax;
  if (dayMax > baseTop) return dayMax;
  const floor = baseTop * lowRatio;
  if (dayMax > 0 && dayMax <= floor) return floor;
  return baseTop;
}

export interface ModelGroup {
  /** Model display name. */
  name: string;
  /** CSS color matching CrossBar's model color palette. */
  color: string;
  tokens: number;
  cost: number;
}

export interface ModelGrouping {
  /** Groups in rank order. */
  groups: ModelGroup[];
  /** Group index for a model name, or -1 for a model the totals lack. */
  indexOf(model: string): number;
}

/**
 * Ranks all non-zero models by the metric, merging snapshots that share a
 * display name. Models with nothing in the metric are left out.
 */
export function groupModels(models: UsageSeriesModel[], metric: Metric): ModelGrouping {
  // Model ids that share a display name ("claude-opus-4-5" and its dated
  // snapshot) are one model to the reader, so they sum into one row.
  const merged = new Map<string, Omit<ModelGroup, "color"> & { ids: string[] }>();
  for (const model of models) {
    const name = modelName(model.model);
    const row = merged.get(name) ?? { name, tokens: 0, cost: 0, ids: [] };
    row.tokens += model.tokens;
    row.cost += model.cost;
    row.ids.push(model.model);
    merged.set(name, row);
  }
  const ranked = [...merged.values()]
    .filter((row) => metricValue(row, metric) > 0)
    .sort(
      (a, b) => metricValue(b, metric) - metricValue(a, metric) || a.name.localeCompare(b.name),
    );

  // Rank sibling models within each color family from newest version to oldest
  // so the top 6 versions stay spaced by 8% lightness without hardcoded thresholds.
  const byFamily = new Map<string, { name: string; version: number }[]>();
  for (const row of ranked) {
    const meta = modelColorMeta(row.ids[0]!);
    const list = byFamily.get(meta.family) ?? [];
    list.push({ name: row.name, version: meta.version });
    byFamily.set(meta.family, list);
  }
  const familyRank = new Map<string, number>();
  for (const list of byFamily.values()) {
    list.sort((a, b) => b.version - a.version || a.name.localeCompare(b.name));
    list.forEach((item, i) => familyRank.set(item.name, i));
  }

  const index = new Map<string, number>();
  const groups: ModelGroup[] = ranked.map((row, i) => {
    for (const id of row.ids) index.set(id, i);
    return {
      name: row.name,
      color: modelColor(row.ids[0]!, familyRank.get(row.name) ?? 0),
      tokens: row.tokens,
      cost: row.cost,
    };
  });
  return { groups, indexOf: (model) => index.get(model) ?? -1 };
}

/** One bucket's amount per group, in the grouping's order. */
export function bucketSegments(
  bucket: UsageSeriesBucket,
  grouping: ModelGrouping,
  metric: Metric,
): number[] {
  const segments = grouping.groups.map(() => 0);
  for (const model of bucket.models) {
    const at = grouping.indexOf(model.model);
    if (at !== -1) segments[at]! += metricValue(model, metric);
  }
  return segments;
}

function clock(start: string): string {
  return start.slice(11, 16);
}

/**
 * Tooltip heading for a bucket. Hourly buckets read "15:00 – 16:00" (the
 * clock times of the bucket's start and the next bucket's start, "24:00"
 * when the next one begins the next day); daily buckets read "Dec 11".
 * `next` is the following bucket's start, absent for the last bucket.
 */
export function bucketRange(
  start: string,
  next: string | undefined,
  bucket: "hour" | "day",
): string {
  if (bucket === "day") {
    const [year, month, day] = start.slice(0, 10).split("-").map(Number);
    return new Date(Date.UTC(year!, month! - 1, day!)).toLocaleDateString("en-US", {
      month: "short",
      day: "numeric",
      timeZone: "UTC",
    });
  }
  const from = clock(start);
  if (next === undefined) {
    const hour = Number(start.slice(11, 13)) + 1;
    return `${from} – ${String(hour).padStart(2, "0")}:${start.slice(14, 16)}`;
  }
  const crossesMidnight = next.slice(0, 10) !== start.slice(0, 10) && clock(next) === "00:00";
  return `${from} – ${crossesMidnight ? "24:00" : clock(next)}`;
}

/** Calendar date YYYY-MM-DD of an instant in an IANA timezone. */
export function dateInZone(date: Date, timeZone: string): string {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).formatToParts(date);
  const pick = (type: string) => parts.find((part) => part.type === type)?.value ?? "";
  return `${pick("year")}-${pick("month")}-${pick("day")}`;
}

/** A YYYY-MM-DD date moved by a whole number of days. */
export function addDays(date: string, days: number): string {
  const [year, month, day] = date.split("-").map(Number);
  return new Date(Date.UTC(year!, month! - 1, day! + days)).toISOString().slice(0, 10);
}

export interface SeriesQuery {
  bucket: "hour" | "day";
  from?: string;
  to?: string;
  hours?: number;
  timezone: string;
}

/**
 * Query for a period: last 24h by hour, 7 or 30 days ending today by day,
 * or a focused calendar day by hour.
 */
export function seriesQuery(
  period: Period,
  now: Date,
  timezone: string,
  focusDay?: string | null,
): SeriesQuery {
  if (focusDay) return { bucket: "hour", from: focusDay, to: focusDay, timezone };
  if (period === "24h") return { bucket: "hour", hours: 24, timezone };
  const to = dateInZone(now, timezone);
  return { bucket: "day", from: addDays(to, period === "7d" ? -6 : -29), to, timezone };
}

/**
 * Top-left origin of a chart tooltip for an anchor point, matching CrossBar's
 * ChartTooltipPlacement: right of the anchor over the left half of the plot
 * and left of it over the right half, clamped 8px inside the container.
 */
export function tooltipOrigin(
  anchor: { x: number; y: number },
  size: { width: number; height: number },
  container: { width: number; height: number },
): { x: number; y: number } {
  let x = anchor.x <= container.width / 2 ? anchor.x + 12 : anchor.x - 12 - size.width;
  x = Math.max(8, Math.min(container.width - 8 - size.width, x));
  const y = Math.max(8, Math.min(container.height - 8 - size.height, anchor.y));
  return { x, y };
}

/**
 * Heading for a focused day: Today, Yesterday, or `2026/12/02 Mon`.
 */
export function formatFocusDay(
  day: string,
  today: string,
  labels: { today: string; yesterday: string },
): string {
  if (day === today) return labels.today;
  if (day === addDays(today, -1)) return labels.yesterday;
  return `${day.replaceAll("-", "/")} ${weekdayLabel(day)}`;
}

/**
 * Five X-axis hour labels for an hourly chart: `00..24` for a calendar day,
 * or the actual rolling 24-hour boundaries for Last 24h.
 */
export function hourlyXLabels(buckets: readonly { start: string }[], isRolling24h: boolean): string[] {
  if (!isRolling24h || buckets.length < 24) return ["00", "06", "12", "18", "24"];
  const startHour = buckets[0]!.start.slice(11, 13);
  if (startHour === "00") return ["00", "06", "12", "18", "24"];
  const lastHour = (Number(buckets[23]!.start.slice(11, 13)) + 1) % 24;
  return [
    startHour,
    buckets[6]!.start.slice(11, 13),
    buckets[12]!.start.slice(11, 13),
    buckets[18]!.start.slice(11, 13),
    String(lastHour).padStart(2, "0"),
  ];
}

/** Index of the last bucket with usage in the metric, or -1. */
export function lastActiveBucket(buckets: UsageSeriesBucket[], metric: Metric): number {
  for (let i = buckets.length - 1; i >= 0; i--) {
    if (metricValue(buckets[i]!, metric) > 0) return i;
  }
  return -1;
}

export type AgeUnit = "now" | "minutes" | "hours" | "days";

/** A time since an instant as a unit and count: just now, 5 min, 2 h, 3 d. */
export function ageSince(iso: string, now: number): { unit: AgeUnit; count: number } | undefined {
  const then = Date.parse(iso);
  if (Number.isNaN(then)) return undefined;
  const minutes = Math.floor(Math.max(0, now - then) / 60_000);
  if (minutes < 1) return { unit: "now", count: 0 };
  if (minutes < 60) return { unit: "minutes", count: minutes };
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return { unit: "hours", count: hours };
  return { unit: "days", count: Math.floor(hours / 24) };
}

/** Short weekday of a daily bucket's start ("Thu"). */
export function weekdayLabel(start: string): string {
  const [year, month, day] = start.slice(0, 10).split("-").map(Number);
  return new Date(Date.UTC(year!, month! - 1, day!)).toLocaleDateString("en-US", {
    weekday: "short",
    timeZone: "UTC",
  });
}

// Surfaces that share one upstream product/quota (Antigravity IDE and CLI)
// collapse into one chip in AgentsMeter, matching Limits and Chronicles.
const AGENT_GROUP_ALIASES: Record<string, string> = {
  "antigravity-cli": "antigravity",
};

/**
 * Merges alias agent entries (such as antigravity + antigravity-cli), drops
 * zero-usage rows, and ranks by the active metric.
 */
export function groupAgents(agents: UsageSeriesAgent[], metric: Metric): UsageSeriesAgent[] {
  const merged = new Map<string, UsageSeriesAgent>();
  for (const entry of agents) {
    const key = AGENT_GROUP_ALIASES[entry.agent] ?? entry.agent;
    const existing = merged.get(key);
    if (existing) {
      existing.tokens += entry.tokens;
      existing.cost += entry.cost;
    } else {
      merged.set(key, { agent: key, tokens: entry.tokens, cost: entry.cost });
    }
  }
  return [...merged.values()]
    .filter((agent) => agent.tokens > 0 || agent.cost > 0)
    .sort(
      (a, b) => metricValue(b, metric) - metricValue(a, metric) || a.agent.localeCompare(b.agent),
    );
}

/**
 * Splits items into balanced rows of at most `maxPerRow` (e.g. 4 -> [2, 2])
 * so wrapping never strands a single chip on a full-width trailing row.
 */
export function splitChipRows<T>(items: readonly T[], maxPerRow = 3): T[][] {
  if (items.length === 0) return [];
  const rowCount = Math.ceil(items.length / maxPerRow);
  const rows: T[][] = [];
  let offset = 0;
  for (let r = 0; r < rowCount; r++) {
    const remaining = items.length - offset;
    const remainingRows = rowCount - r;
    const take = Math.ceil(remaining / remainingRows);
    rows.push(items.slice(offset, offset + take));
    offset += take;
  }
  return rows;
}
