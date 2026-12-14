import { describe, expect, it } from "vite-plus/test";
import {
  addDays,
  ageSince,
  bucketRange,
  bucketSegments,
  dateInZone,
  focusAxisTarget,
  formatAxisTick,
  formatCost,
  formatFocusDay,
  formatShare,
  formatTokens,
  groupAgents,
  groupModels,
  hourlyXLabels,
  lastActiveBucket,
  niceAxis,
  percentile,
  seriesQuery,
  splitBigNumber,
  splitChipRows,
  tooltipOrigin,
  weekdayLabel,
} from "./tokens.js";

describe("formatTokens", () => {
  it.each([
    [38_400_000, "38.4M"],
    [8_000_000, "8.0M"],
    [150_000, "150K"],
    [842, "842"],
    [0, "0"],
    [999_600, "1.0M"],
    [1_200_000_000, "1.20B"],
    [1_234_000_000, "1.23B"],
  ])("%s reads %s", (tokens, want) => {
    expect(formatTokens(tokens)).toBe(want);
  });
});

describe("formatCost", () => {
  it.each([
    [41.2, "$41.20"],
    [0.1, "$0.10"],
    [0, "$0.00"],
    [1234.5, "$1,234.50"],
    [0.001, "<$0.01"],
  ])("%s reads %s", (cost, want) => {
    expect(formatCost(cost)).toBe(want);
  });
});

describe("splitBigNumber", () => {
  it.each([
    [38_400_000, "tokens", { value: "38.4", unit: "M" }],
    [150_000, "tokens", { value: "150", unit: "K" }],
    [842, "tokens", { value: "842", unit: "" }],
    [41.2, "cost", { value: "$41", unit: ".20" }],
    [1234.5, "cost", { value: "$1,234", unit: ".50" }],
  ] as const)("%s as %s", (value, metric, want) => {
    expect(splitBigNumber(value, metric)).toEqual(want);
  });
});

describe("formatShare", () => {
  it("rounds to one decimal place", () => {
    expect(formatShare(17_500_000, 38_400_000)).toBe("45.6%");
    expect(formatShare(150_000, 38_400_000)).toBe("0.4%");
    expect(formatShare(38_400_000, 38_400_000)).toBe("100.0%");
  });

  it("shows <0.1% for a small nonzero share and 0% for none", () => {
    expect(formatShare(15_000, 38_400_000)).toBe("<0.1%");
    expect(formatShare(0, 38_400_000)).toBe("0%");
    expect(formatShare(5, 0)).toBe("0%");
  });
});

describe("niceAxis", () => {
  it("tops the chart at a round value above the tallest bar", () => {
    expect(niceAxis(10_500_000, 1_000_000)).toEqual({
      top: 12_000_000,
      ticks: [12_000_000, 8_000_000, 4_000_000, 0],
    });
    expect(niceAxis(150_000, 1_000_000).ticks).toEqual([150_000, 100_000, 50_000, 0]);
    expect(niceAxis(41.2, 1).ticks).toEqual([45, 30, 15, 0]);
  });

  it("falls back to the empty step when nothing was used", () => {
    expect(niceAxis(0, 1_000_000).ticks).toEqual([3_000_000, 2_000_000, 1_000_000, 0]);
  });

  it("always holds the tallest bar and avoids 300M jumps under 200M", () => {
    for (const max of [1, 7, 99_999, 3_400_001, 120_000_000]) {
      expect(niceAxis(max, 1).top).toBeGreaterThanOrEqual(max);
    }
    expect(niceAxis(175_000_000, 1_000_000)).toEqual({
      top: 200_000_000,
      ticks: [200_000_000, 150_000_000, 100_000_000, 50_000_000, 0],
    });
  });
});

describe("formatAxisTick", () => {
  it.each([
    [0, "tokens", "0"],
    [12_000_000, "tokens", "12M"],
    [7_500_000, "tokens", "7.5M"],
    [50_000, "tokens", "50K"],
    [0, "cost", "$0"],
    [12, "cost", "$12"],
    [7.5, "cost", "$7.50"],
  ] as const)("%s as %s reads %s", (value, metric, want) => {
    expect(formatAxisTick(value, metric)).toBe(want);
  });
});

const models = [
  { model: "m1", tokens: 700, cost: 1 },
  { model: "m2", tokens: 600, cost: 9 },
  { model: "m3", tokens: 500, cost: 2 },
  { model: "m4", tokens: 400, cost: 3 },
  { model: "m5", tokens: 300, cost: 4 },
  { model: "m6", tokens: 200, cost: 5 },
  { model: "m7", tokens: 100, cost: 6 },
  { model: "free", tokens: 50, cost: 0 },
];

describe("groupModels", () => {
  it("ranks all non-zero models by tokens without grouping into Other", () => {
    const { groups, indexOf } = groupModels(models, "tokens");
    expect(groups.map((g) => [g.name, g.tokens])).toEqual([
      ["m1", 700],
      ["m2", 600],
      ["m3", 500],
      ["m4", 400],
      ["m5", 300],
      ["m6", 200],
      ["m7", 100],
      ["free", 50],
    ]);
    expect(groups.every((g) => g.color.startsWith("oklch("))).toBe(true);
    expect(indexOf("m2")).toBe(1);
    expect(indexOf("m7")).toBe(6);
    expect(indexOf("free")).toBe(7);
    expect(indexOf("unknown")).toBe(-1);
  });

  it("ranks by cost when cost is shown and leaves out models with no cost", () => {
    const { groups } = groupModels(models, "cost");
    expect(groups.map((g) => g.name)).toEqual(["m2", "m7", "m6", "m5", "m4", "m3", "m1"]);
  });

  it("gives distinct lightness steps to sibling versions in the same family", () => {
    const siblings = [
      { model: "gpt-6.1-sol", tokens: 500, cost: 1 },
      { model: "gpt-6.3-sol", tokens: 300, cost: 1 },
      { model: "gpt-6.2-sol", tokens: 400, cost: 1 },
      { model: "gpt-6-sol", tokens: 200, cost: 1 },
      { model: "gpt-5.6", tokens: 150, cost: 1 },
      { model: "gpt-5.5", tokens: 100, cost: 1 },
      { model: "gpt-5.4", tokens: 50, cost: 1 },
    ];
    const { groups } = groupModels(siblings, "tokens");
    const byName = new Map(groups.map((g) => [g.name, g.color]));
    expect(byName.get("GPT-6.3 Sol")).toBe("oklch(0.49 0.18 261)");
    expect(byName.get("GPT-6.2 Sol")).toBe("oklch(0.57 0.162 261)");
    expect(byName.get("GPT-6.1 Sol")).toBe("oklch(0.65 0.144 261)");
    expect(byName.get("GPT-6 Sol")).toBe("oklch(0.73 0.126 261)");
    expect(byName.get("GPT-5.6")).toBe("oklch(0.81 0.108 261)");
    expect(byName.get("GPT-5.5")).toBe("oklch(0.825 0.063 261)");
    expect(byName.get("GPT-5.4")).toBe("oklch(0.84 0.063 261)");
  });

  it("orders fable versions newest-first instead of alphabetically", () => {
    const { groups } = groupModels(
      [
        { model: "claude-fable-5", tokens: 300, cost: 1 },
        { model: "claude-fable-5.1", tokens: 200, cost: 1 },
        { model: "claude-fable-5.2", tokens: 100, cost: 1 },
      ],
      "tokens",
    );
    const byName = new Map(groups.map((g) => [g.name, g.color]));
    expect(byName.get("Fable 5.2")).toBe("oklch(0.63 0.21 347)");
    expect(byName.get("Fable 5.1")).toBe("oklch(0.7 0.189 347)");
    expect(byName.get("Fable 5")).toBe("oklch(0.77 0.168 347)");
  });
});

describe("bucketSegments", () => {
  it("lays a bucket's models out in group order", () => {
    const grouping = groupModels(models, "tokens");
    const bucket = {
      start: "2026-12-11T15:00:00+09:00",
      tokens: 960,
      cost: 0,
      models: [
        { model: "m1", tokens: 100, cost: 0 },
        { model: "m7", tokens: 30, cost: 0 },
        { model: "free", tokens: 20, cost: 0 },
      ],
    };
    expect(bucketSegments(bucket, grouping, "tokens")).toEqual([100, 0, 0, 0, 0, 0, 30, 20]);
  });
});

describe("bucketRange", () => {
  it("reads hourly buckets as clock ranges with an en dash", () => {
    expect(bucketRange("2026-12-11T15:00:00+09:00", "2026-12-11T16:00:00+09:00", "hour")).toBe(
      "15:00 – 16:00",
    );
  });

  it("ends the last hour of the day at 24:00", () => {
    expect(bucketRange("2026-12-11T23:00:00+09:00", "2026-12-12T00:00:00+09:00", "hour")).toBe(
      "23:00 – 24:00",
    );
    expect(bucketRange("2026-12-11T23:00:00+09:00", undefined, "hour")).toBe("23:00 – 24:00");
  });

  it("reads a daily bucket as its date", () => {
    expect(bucketRange("2026-12-11T00:00:00+09:00", "2026-12-12T00:00:00+09:00", "day")).toBe(
      "Dec 11",
    );
  });
});

describe("weekdayLabel", () => {
  it("names the weekday of the bucket's own date", () => {
    expect(weekdayLabel("2026-12-11T00:00:00+09:00")).toBe("Fri");
  });
});

describe("dates and series queries", () => {
  it("takes today's date in the requested timezone", () => {
    const instant = new Date("2026-12-11T20:00:00Z");
    expect(dateInZone(instant, "Asia/Seoul")).toBe("2026-12-12");
    expect(dateInZone(instant, "America/Los_Angeles")).toBe("2026-12-11");
  });

  it("moves dates across month and year ends", () => {
    expect(addDays("2026-12-06", -6)).toBe("2026-11-30");
    expect(addDays("2026-01-03", -6)).toBe("2025-12-28");
  });

  it("asks for last 24h by trailing 24 hours, or a focused day by hour", () => {
    const now = new Date("2026-12-11T20:00:00Z");
    expect(seriesQuery("24h", now, "Asia/Seoul")).toEqual({
      bucket: "hour",
      hours: 24,
      timezone: "Asia/Seoul",
    });
    expect(seriesQuery("7d", now, "Asia/Seoul", "2026-12-10")).toEqual({
      bucket: "hour",
      from: "2026-12-10",
      to: "2026-12-10",
      timezone: "Asia/Seoul",
    });
  });

  it("formats focused day labels as Today, Yesterday, or YYYY/MM/DD Weekday", () => {
    const labels = { today: "Today", yesterday: "Yesterday" };
    expect(formatFocusDay("2026-12-12", "2026-12-12", labels)).toBe("Today");
    expect(formatFocusDay("2026-12-11", "2026-12-12", labels)).toBe("Yesterday");
    expect(formatFocusDay("2026-12-02", "2026-12-12", labels)).toBe("2026/12/02 Wed");
  });

  it("places tooltips opposite the pointer side and clamps within the plot", () => {
    const size = { width: 140, height: 60 };
    const container = { width: 400, height: 160 };
    expect(tooltipOrigin({ x: 80, y: 40 }, size, container)).toEqual({ x: 92, y: 40 });
    expect(tooltipOrigin({ x: 300, y: 40 }, size, container)).toEqual({ x: 148, y: 40 });
    expect(tooltipOrigin({ x: 395, y: 150 }, size, container)).toEqual({ x: 243, y: 92 });
  });

  it("computes rolling 24h and calendar-day X labels", () => {
    const rolling = Array.from({ length: 24 }, (_, i) => {
      const h = (22 + i) % 24;
      return { start: `2026-12-11T${String(h).padStart(2, "0")}:00:00+09:00` };
    });
    expect(hourlyXLabels(rolling, true)).toEqual(["22", "04", "10", "16", "22"]);
    expect(hourlyXLabels(rolling, false)).toEqual(["00", "06", "12", "18", "24"]);
  });

  it("asks for 7 and 30 days by day ending today in the timezone", () => {
    const now = new Date("2026-12-11T20:00:00Z");
    expect(seriesQuery("7d", now, "Asia/Seoul")).toEqual({
      bucket: "day",
      from: "2026-12-06",
      to: "2026-12-12",
      timezone: "Asia/Seoul",
    });
    expect(seriesQuery("30d", now, "Asia/Seoul")).toMatchObject({
      from: "2026-11-13",
      to: "2026-12-12",
    });
  });
});

describe("lastActiveBucket", () => {
  const bucket = (tokens: number, cost: number) => ({
    start: "x",
    tokens,
    cost,
    models: [],
  });

  it("finds the latest bucket with usage in the metric", () => {
    const buckets = [bucket(0, 0), bucket(5, 0.5), bucket(0, 0), bucket(0, 0)];
    expect(lastActiveBucket(buckets, "tokens")).toBe(1);
    expect(lastActiveBucket([bucket(5, 0), bucket(0, 0)], "cost")).toBe(-1);
  });
});

describe("ageSince", () => {
  const now = Date.parse("2026-12-11T12:00:00Z");
  it.each([
    ["2026-12-11T11:59:40Z", { unit: "now", count: 0 }],
    ["2026-12-11T11:55:00Z", { unit: "minutes", count: 5 }],
    ["2026-12-11T10:00:00Z", { unit: "hours", count: 2 }],
    ["2026-12-08T12:00:00Z", { unit: "days", count: 3 }],
  ])("%s", (iso, want) => {
    expect(ageSince(iso, now)).toEqual(want);
  });

  it("has no age for a malformed time", () => {
    expect(ageSince("", now)).toBeUndefined();
  });
});

describe("groupAgents", () => {
  it("merges antigravity and antigravity-cli into antigravity and drops zeros", () => {
    const grouped = groupAgents(
      [
        { agent: "claude", tokens: 900, cost: 20 },
        { agent: "antigravity", tokens: 700, cost: 260 },
        { agent: "antigravity-cli", tokens: 145, cost: 65 },
        { agent: "codex", tokens: 0, cost: 0 },
      ],
      "tokens",
    );
    expect(grouped).toEqual([
      { agent: "claude", tokens: 900, cost: 20 },
      { agent: "antigravity", tokens: 845, cost: 325 },
    ]);
  });

  it("promotes standalone antigravity-cli to antigravity", () => {
    expect(groupAgents([{ agent: "antigravity-cli", tokens: 145, cost: 65 }], "cost")).toEqual([
      { agent: "antigravity", tokens: 145, cost: 65 },
    ]);
  });
});

describe("splitChipRows", () => {
  it.each([
    [0, []],
    [1, [[0]]],
    [
      4,
      [
        [0, 1],
        [2, 3],
      ],
    ],
    [
      5,
      [
        [0, 1, 2],
        [3, 4],
      ],
    ],
    [
      6,
      [
        [0, 1, 2],
        [3, 4, 5],
      ],
    ],
    [
      7,
      [
        [0, 1, 2],
        [3, 4],
        [5, 6],
      ],
    ],
    [
      9,
      [
        [0, 1, 2],
        [3, 4, 5],
        [6, 7, 8],
      ],
    ],
  ])("splits %i items into balanced rows", (count, want) => {
    const items = Array.from({ length: count }, (_, i) => i);
    expect(splitChipRows(items)).toEqual(want);
  });

  it("computes positive percentiles and focus-day axis targets (p95 / 20%)", () => {
    expect(percentile([0, 0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100], 0.95)).toBeCloseTo(95.5, 2);
    expect(percentile([0, 0], 0.95)).toBe(0);

    expect(focusAxisTarget(60, 100, 0.2)).toBe(100);
    expect(focusAxisTarget(300, 100, 0.2)).toBe(300);
    expect(focusAxisTarget(4, 100, 0.2)).toBeCloseTo(20, 6);
    expect(focusAxisTarget(0, 100, 0.2)).toBe(100);
  });
});
