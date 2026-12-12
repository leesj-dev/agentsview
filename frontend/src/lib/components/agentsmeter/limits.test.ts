import { describe, expect, it } from "vite-plus/test";
import type { LimitsAccount } from "../../api/generated/index.js";
import {
  buildProviders,
  buildRows,
  consumptionPercent,
  distributeColumns,
  elapsedPercent,
  filledTicks,
  formatReset,
  resourceLabel,
  severity,
  type MeterRow,
} from "./limits.js";

const NOW = Date.parse("2026-12-11T00:00:00Z");
const HOUR = 3_600_000;
const iso = (offsetMs: number) => new Date(NOW + offsetMs).toISOString();

function account(
  id: string,
  displayName: string,
  resources: LimitsAccount["resources"],
  extra: Partial<LimitsAccount> = {},
): LimitsAccount {
  return {
    account_id: id,
    provider_kind: id.split("@")[0]!,
    display_name: displayName,
    fetched_at: iso(-60_000),
    observed_at: iso(-30_000),
    stale: false,
    resources,
    ...extra,
  };
}

describe("severity", () => {
  it.each([
    [0, "ok"],
    [69.9, "ok"],
    [70, "warn"],
    [89.9, "warn"],
    [90, "hot"],
    [120, "hot"],
  ] as const)("%s percent is %s", (percent, want) => {
    expect(severity(percent)).toBe(want);
  });
});

describe("resourceLabel", () => {
  it.each([
    ["session", "Session"],
    ["weekly", "Weekly"],
    ["gemini_5h", "Gemini 5h"],
    ["opusWeekly", "Opus Weekly"],
    ["nonGeminiSession", "Other Session"],
    ["nonGeminiWeekly", "Other Weekly"],
    ["extra-usage", "Extra Usage"],
  ])("%s reads %s", (key, want) => {
    expect(resourceLabel(key)).toBe(want);
  });
});

describe("consumptionPercent", () => {
  it("divides used by limit when both are reported", () => {
    expect(consumptionPercent({ used: 30, limit: 120 })).toBe(25);
  });

  it("takes used as the percent for a percent unit without a limit", () => {
    expect(consumptionPercent({ unit: "percent", used: 42 })).toBe(42);
  });

  it("falls back to utilization as a 0 to 1 fraction", () => {
    expect(consumptionPercent({ utilization: 0.42 })).toBeCloseTo(42);
  });

  it("does not invent a value when nothing usable is reported", () => {
    expect(consumptionPercent({ kind: "consumption", unit: "tokens" })).toBeUndefined();
    expect(consumptionPercent({ used: 5, limit: 0, unit: "tokens" })).toBeUndefined();
  });
});

describe("elapsedPercent", () => {
  it("is the share of the window already past", () => {
    // A 5 hour window that resets in 1h12m is 76% through.
    expect(elapsedPercent(iso(1.2 * HOUR), 18000, NOW)).toBeCloseTo(76);
  });

  it("is undefined without a window or reset time", () => {
    expect(elapsedPercent(undefined, 18000, NOW)).toBeUndefined();
    expect(elapsedPercent(iso(HOUR), undefined, NOW)).toBeUndefined();
    expect(elapsedPercent(iso(HOUR), 0, NOW)).toBeUndefined();
  });

  it("is undefined once the reset time has passed", () => {
    expect(elapsedPercent(iso(-HOUR), 18000, NOW)).toBeUndefined();
  });

  it("stays at 0 when the window has not begun", () => {
    expect(elapsedPercent(iso(10 * HOUR), 18000, NOW)).toBe(0);
  });
});

describe("formatReset", () => {
  it.each([
    [1.2 * HOUR, "1h 12m"],
    [3 * 24 * HOUR + 6.5 * HOUR, "3d 6h"],
    [5 * 24 * HOUR, "5d 0h"],
    [42 * 60_000, "42m"],
    [30_000, "<1m"],
  ])("%s ms ahead reads %s", (offset, want) => {
    expect(formatReset(iso(offset), NOW)).toBe(want);
  });

  it("has nothing to show for a past, missing or malformed time", () => {
    expect(formatReset(iso(-1000), NOW)).toBeUndefined();
    expect(formatReset(undefined, NOW)).toBeUndefined();
    expect(formatReset("soon", NOW)).toBeUndefined();
  });
});

describe("filledTicks", () => {
  it.each([
    [0, 0],
    [47, 14],
    [82, 25],
    [100, 30],
    [150, 30],
    [-5, 0],
  ])("%s percent fills %s of 30 ticks", (percent, want) => {
    expect(filledTicks(percent)).toBe(want);
  });
});

describe("buildRows", () => {
  const resources = {
    credits: { kind: "balance", unit: "credits", available: 1821 },
    weekly: {
      kind: "consumption",
      unit: "percent",
      used: 47,
      limit: 100,
      resetsAt: iso(78 * HOUR),
      windowSeconds: 604800,
      today_delta: 12,
    },
    session: {
      kind: "consumption",
      unit: "percent",
      used: 82,
      limit: 100,
      resetsAt: iso(1.2 * HOUR),
      windowSeconds: 18000,
    },
    empty: { kind: "consumption", unit: "percent" },
  };

  it("lists meters shortest window first, then values, and drops resources with nothing reported", () => {
    const rows = buildRows(resources, NOW);
    expect(rows.map((row) => row.label)).toEqual(["Session", "Weekly", "Credits"]);
  });

  it("fills a meter from what the provider reported", () => {
    const [session, weekly] = buildRows(resources, NOW) as MeterRow[];
    expect(session).toMatchObject({
      percent: 82,
      severity: "warn",
      filled: 25,
      reset: "1h 12m",
      todayDelta: undefined,
    });
    expect(session!.pace).toBeCloseTo(76);
    expect(weekly).toMatchObject({ percent: 47, severity: "ok", reset: "3d 6h", todayDelta: 12 });
  });

  it("shows a balance as a formatted value", () => {
    const rows = buildRows(resources, NOW);
    expect(rows[2]).toEqual({ kind: "value", key: "credits", label: "Credits", value: "1,821" });
  });

  it("hides zero reset and credit balances while keeping other zero values", () => {
    const rows = buildRows(
      {
        rateLimitResets: { kind: "balance", unit: "resets", available: 0 },
        credits: { kind: "balance", unit: "credits", available: 0 },
        purchasedCredits: { kind: "balance", unit: "usd", available: 0 },
        session: { kind: "consumption", unit: "percent", used: 0 },
        requests: { kind: "balance", unit: "calls", available: 0 },
      },
      NOW,
    );
    expect(rows.map((row) => row.key)).toEqual(["session", "requests"]);

    const nonzero = buildRows(
      {
        rateLimitResets: { kind: "balance", unit: "resets", available: 1 },
        credits: { kind: "balance", unit: "credits", available: 2 },
      },
      NOW,
    );
    expect(nonzero.map((row) => row.key)).toEqual(["credits", "rateLimitResets"]);
  });

  it("leaves out the reset and pace a provider did not report instead of zeroing them", () => {
    const [row] = buildRows(
      { session: { kind: "consumption", unit: "percent", used: 10 } },
      NOW,
    ) as MeterRow[];
    expect(row!.percent).toBe(10);
    expect(row!.reset).toBeUndefined();
    expect(row!.pace).toBeUndefined();
    expect(row!.todayDelta).toBeUndefined();
  });

  it("appends a unit that the label does not already say", () => {
    const [row] = buildRows({ requests: { kind: "balance", unit: "calls", available: 12 } }, NOW);
    expect(row).toMatchObject({ kind: "value", value: "12 calls" });
  });
});

describe("buildProviders", () => {
  const session = (used: number) => ({
    session: { kind: "consumption", unit: "percent", used, limit: 100 },
  });

  it("orders providers Claude, ChatGPT, Antigravity, then the rest by name", () => {
    const providers = buildProviders(
      [
        account("zed@1", "z@example.com", session(1)),
        account("antigravity@1", "a@example.com", session(1)),
        account("codex@1", "c@example.com", session(1)),
        account("amp@1", "m@example.com", session(1)),
        account("claude@1", "l@example.com", session(1)),
      ],
      NOW,
    );
    expect(providers.map((p) => p.name)).toEqual([
      "Claude",
      "ChatGPT",
      "Antigravity",
      "Amp",
      "Zed",
    ]);
  });

  it("orders accounts by their highest meter and keeps plan and stale flags", () => {
    const [claude] = buildProviders(
      [
        account("claude@low", "low@example.com", session(23), { plan: "Team" }),
        account("claude@high", "high@example.com", session(82), { stale: true }),
      ],
      NOW,
    );
    expect(claude!.accounts.map((a) => a.name)).toEqual(["high@example.com", "low@example.com"]);
    expect(claude!.accounts[0]).toMatchObject({ stale: true, plan: undefined });
    expect(claude!.accounts[1]).toMatchObject({ stale: false, plan: "Team" });
  });

  it("omits a repeated provider name from account labels", () => {
    const providers = buildProviders(
      [
        account("claude@1", "Claude · user@example.com", session(1)),
        account("codex@1", "ChatGPT · team@example.com", session(1)),
        account("claude@2", "Custom · account", session(1)),
      ],
      NOW,
    );
    expect(providers[0]!.accounts.map((a) => a.name)).toEqual([
      "Custom · account",
      "user@example.com",
    ]);
    expect(providers[1]!.accounts[0]!.name).toBe("team@example.com");
  });

  it("drops an account that reported no resources and the provider left with none", () => {
    const providers = buildProviders(
      [account("claude", "Claude", {}), account("codex@1", "c@example.com", session(5))],
      NOW,
    );
    expect(providers.map((p) => p.kind)).toEqual(["codex"]);
  });

  it("gives only Antigravity its own refresh button", () => {
    const providers = buildProviders(
      [
        account("claude@1", "a@example.com", session(1)),
        account("antigravity@1", "b@example.com", session(1)),
      ],
      NOW,
    );
    expect(providers.map((p) => p.manualRefresh)).toEqual([false, true]);
  });
});

describe("distributeColumns", () => {
  const rows = (n: number) =>
    Object.fromEntries(
      Array.from({ length: n }, (_, i) => [
        `window${i}`,
        { kind: "consumption", unit: "percent", used: 1, limit: 100 },
      ]),
    );

  it("puts each card in the shortest column so both stay balanced", () => {
    const providers = buildProviders(
      [
        account("claude@1", "a@example.com", rows(2)),
        account("claude@2", "b@example.com", rows(2)),
        account("codex@1", "c@example.com", rows(3)),
        account("codex@2", "d@example.com", rows(2)),
        account("antigravity@1", "e@example.com", rows(2)),
      ],
      NOW,
    );
    const columns = distributeColumns(providers, 2);
    expect(columns.map((column) => column.map((p) => p.name))).toEqual([
      ["Claude", "Antigravity"],
      ["ChatGPT"],
    ]);
  });

  it("keeps a single column in provider order", () => {
    const providers = buildProviders(
      [account("claude@1", "a@example.com", rows(1)), account("codex@1", "b@example.com", rows(1))],
      NOW,
    );
    expect(distributeColumns(providers, 1).map((c) => c.map((p) => p.name))).toEqual([
      ["Claude", "ChatGPT"],
    ]);
  });
});
