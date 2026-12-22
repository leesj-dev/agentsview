// Pure view logic for the agentsmeter Limits tab: turns the limits API
// payload into the rows the cards draw. Resources pass through from the
// limits CLI as received, so every read here tolerates a missing or
// unexpected field instead of filling in zeros.

import type { LimitsAccount } from "../../api/generated/index.js";
import { agentLabel } from "../../utils/agents.js";

/** Number of ticks in a usage bar. */
export const TICK_COUNT = 30;

export type Severity = "ok" | "warn" | "hot";

/** Percent at which a bar turns the warning color. */
export const WARN_PERCENT = 70;
/** Percent at which a bar turns the alert color. */
export const HOT_PERCENT = 90;

export function severity(percent: number): Severity {
  if (percent >= HOT_PERCENT) return "hot";
  if (percent >= WARN_PERCENT) return "warn";
  return "ok";
}

type Resource = Record<string, unknown>;

function num(resource: Resource, key: string): number | undefined {
  const value = resource[key];
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function str(resource: Resource, key: string): string | undefined {
  const value = resource[key];
  return typeof value === "string" && value !== "" ? value : undefined;
}

/**
 * A resource key as a row label: "session" and "weekly" read as Session and
 * Weekly, other keys are title-cased word by word ("gemini_5h" becomes
 * "Gemini 5h", "opusWeekly" becomes "Opus Weekly").
 */
export function resourceLabel(key: string): string {
  if (key === "nonGeminiSession") return "Other Session";
  if (key === "nonGeminiWeekly") return "Other Weekly";
  return key
    .replace(/([a-z])([A-Z])/g, "$1 $2")
    .split(/[\s_.-]+/)
    .filter((word) => word !== "")
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");
}

/**
 * Percent of a consumption resource used, from used and limit when both are
 * reported, else from a percent-unit used, else from utilization (0 to 1).
 * Undefined when the provider reported none of them.
 */
export function consumptionPercent(resource: Resource): number | undefined {
  const used = num(resource, "used");
  const limit = num(resource, "limit");
  if (used !== undefined && limit !== undefined && limit > 0) {
    return (used / limit) * 100;
  }
  if (used !== undefined && str(resource, "unit") === "percent") return used;
  const utilization = num(resource, "utilization");
  if (utilization !== undefined) return utilization * 100;
  return undefined;
}

/**
 * How far through its window the resource is, as a percent: the share of
 * windowSeconds elapsed before resetsAt. Undefined without both fields, or
 * when the reset time has already passed (the reading predates it).
 */
export function elapsedPercent(
  resetsAt: string | undefined,
  windowSeconds: number | undefined,
  now: number,
): number | undefined {
  if (resetsAt === undefined || windowSeconds === undefined || windowSeconds <= 0) {
    return undefined;
  }
  const reset = Date.parse(resetsAt);
  if (Number.isNaN(reset) || now > reset) return undefined;
  const windowMs = windowSeconds * 1000;
  const elapsed = ((now - (reset - windowMs)) / windowMs) * 100;
  return Math.min(100, Math.max(0, elapsed));
}

/**
 * Time left until a reset as "3d 6h", "1h 12m" or "42m". Undefined when the
 * time is missing, unparsable or already past.
 */
export function formatReset(resetsAt: string | undefined, now: number): string | undefined {
  if (resetsAt === undefined) return undefined;
  const reset = Date.parse(resetsAt);
  if (Number.isNaN(reset)) return undefined;
  const ms = reset - now;
  if (ms <= 0) return undefined;
  const minutes = Math.floor(ms / 60_000);
  if (minutes < 1) return "<1m";
  const days = Math.floor(minutes / 1440);
  const hours = Math.floor((minutes % 1440) / 60);
  if (days >= 1) return `${days}d ${hours}h`;
  if (hours >= 1) return `${hours}h ${minutes % 60}m`;
  return `${minutes}m`;
}

/** How many of the 30 ticks are filled for a percent. */
export function filledTicks(percent: number): number {
  return Math.min(TICK_COUNT, Math.max(0, Math.round((percent / 100) * TICK_COUNT)));
}

export interface MeterRow {
  kind: "meter";
  key: string;
  label: string;
  percent: number;
  severity: Severity;
  filled: number;
  /** Percent of the window elapsed; undefined when not reported. */
  pace?: number;
  /** Time to reset; undefined when not reported or already past. */
  reset?: string;
  /** Percentage points of the current window used today; weekly windows only. */
  todayDelta?: number;
  windowSeconds?: number;
}

export interface ValueRow {
  kind: "value";
  key: string;
  label: string;
  value: string;
}

export type LimitRow = MeterRow | ValueRow;

function formatAmount(value: number): string {
  return Number.isInteger(value)
    ? value.toLocaleString("en-US")
    : value.toLocaleString("en-US", { maximumFractionDigits: 2 });
}

function valueRow(key: string, resource: Resource): ValueRow | undefined {
  const amount = num(resource, "available") ?? num(resource, "used");
  if (amount === undefined) return undefined;
  if (amount === 0 && (key === "rateLimitResets" || /credits$/i.test(key))) return undefined;
  const unit = str(resource, "unit");
  // "credits" is already the row label; other units say what the number is.
  const showUnit = unit !== undefined && unit.toLowerCase() !== key.toLowerCase();
  // Units arrive as English plurals ("resets"), so one of them drops the s.
  const shown = amount === 1 ? unit?.replace(/s$/i, "") : unit;
  const suffix = showUnit && unit !== "percent" ? ` ${shown}` : "";
  return { kind: "value", key, label: resourceLabel(key), value: formatAmount(amount) + suffix };
}

/**
 * Rows for one account: consumption resources as meters (shortest window
 * first), then balances and other plain values. A resource the provider
 * reported nothing usable for is omitted.
 */
export function buildRows(resources: LimitsAccount["resources"], now: number): LimitRow[] {
  const meters: MeterRow[] = [];
  const values: ValueRow[] = [];
  for (const [key, resource] of Object.entries(resources ?? {})) {
    if (resource === null || typeof resource !== "object") continue;
    const kind = str(resource, "kind");
    const percent = kind === "balance" ? undefined : consumptionPercent(resource);
    if (percent !== undefined) {
      const windowSeconds = num(resource, "windowSeconds");
      const resetsAt = str(resource, "resetsAt");
      meters.push({
        kind: "meter",
        key,
        label: resourceLabel(key),
        percent,
        severity: severity(percent),
        filled: filledTicks(percent),
        pace: elapsedPercent(resetsAt, windowSeconds, now),
        reset: formatReset(resetsAt, now),
        todayDelta: num(resource, "today_delta"),
        windowSeconds,
      });
      continue;
    }
    const row = valueRow(key, resource);
    if (row) values.push(row);
  }
  meters.sort(
    (a, b) =>
      (a.windowSeconds ?? Number.POSITIVE_INFINITY) -
        (b.windowSeconds ?? Number.POSITIVE_INFINITY) || a.key.localeCompare(b.key),
  );
  values.sort((a, b) => a.key.localeCompare(b.key));
  return [...meters, ...values];
}

export interface AccountView {
  id: string;
  name: string;
  plan?: string;
  stale: boolean;
  fetchedAt: string;
  rows: LimitRow[];
  /**
   * Whether the account's coding agent on the limits machine is signed in
   * to it, and whether it can be switched to it. Absent when no switch
   * command reports the account.
   */
  signIn?: { active: boolean; switchable: boolean };
}

export interface ProviderView {
  kind: string;
  /** Display name: ChatGPT for codex, else the agent's label. */
  name: string;
  /** Agent key whose brand mark stands for the provider. */
  agent: string;
  accounts: AccountView[];
}

/** The coding agent whose sign-ins a provider's switch changes: Claude stands for Claude Code and the Claude app. */
export function signInAgent(kind: string): string {
  return kind === "codex" ? "Codex" : kind === "claude" ? "Claude" : agentLabel(kind);
}

const PROVIDER_ORDER = ["claude", "codex", "antigravity", "gemini"];

export function providerName(kind: string): string {
  return kind === "codex" ? "ChatGPT" : agentLabel(kind);
}

function accountName(name: string, kind: string): string {
  const separator = " · ";
  const at = name.indexOf(separator);
  if (at < 0) return name;
  const prefix = name.slice(0, at).toLowerCase();
  const label = name.slice(at + separator.length);
  return label && (prefix === providerName(kind).toLowerCase() || prefix === kind.toLowerCase())
    ? label
    : name;
}

/**
 * Cards for the Limits tab: one per provider kind in a fixed order (Claude,
 * ChatGPT, Antigravity, Gemini, then the rest by name), keeping the account
 * order reported by the limits command. Accounts with nothing to show are
 * dropped, and so are providers left without accounts.
 */
export function buildProviders(accounts: LimitsAccount[], now: number): ProviderView[] {
  const byKind = new Map<string, AccountView[]>();
  for (const account of accounts) {
    const rows = buildRows(account.resources, now);
    if (rows.length === 0) continue;
    const view: AccountView = {
      id: account.account_id,
      name: accountName(account.display_name, account.provider_kind),
      plan: account.plan || undefined,
      stale: account.stale,
      fetchedAt: account.fetched_at,
      rows,
    };
    if (account.sign_in) view.signIn = { ...account.sign_in };
    const list = byKind.get(account.provider_kind);
    if (list) list.push(view);
    else byKind.set(account.provider_kind, [view]);
  }
  const rank = (kind: string): number => {
    const at = PROVIDER_ORDER.indexOf(kind);
    return at === -1 ? PROVIDER_ORDER.length : at;
  };
  return [...byKind.entries()]
    .sort(([a], [b]) => rank(a) - rank(b) || a.localeCompare(b))
    .map(([kind, list]) => ({
      kind,
      name: providerName(kind),
      agent: kind,
      accounts: list,
    }));
}

/** Rough card height in rows, for balancing the desktop columns. */
function cardWeight(provider: ProviderView): number {
  return 1 + provider.accounts.reduce((sum, account) => sum + 1 + account.rows.length, 0);
}

/**
 * Splits the cards over columns, each card going to the currently shortest
 * column, so the desktop layout stays balanced without reordering cards
 * within a column.
 */
export function distributeColumns(providers: ProviderView[], columns: number): ProviderView[][] {
  const result: ProviderView[][] = Array.from({ length: Math.max(1, columns) }, () => []);
  const heights = result.map(() => 0);
  for (const provider of providers) {
    let target = 0;
    for (let i = 1; i < heights.length; i++) {
      if (heights[i]! < heights[target]!) target = i;
    }
    result[target]!.push(provider);
    heights[target]! += cardWeight(provider);
  }
  return result;
}
