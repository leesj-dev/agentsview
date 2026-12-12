import { describe, expect, it } from "vite-plus/test";
import {
  addDays,
  ageSince,
  bucketRange,
  bucketSegments,
  dateInZone,
  formatAxisTick,
  formatCost,
  formatShare,
  formatTokens,
  groupModels,
  lastActiveBucket,
  niceAxis,
  seriesQuery,
  splitBigNumber,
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
    [1_200_000_000, "1.2B"],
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
  it("rounds to whole percent", () => {
    expect(formatShare(17_500_000, 38_400_000)).toBe("46%");
  });

  it("shows <1% for a small nonzero share and 0% for none", () => {
    expect(formatShare(150_000, 38_400_000)).toBe("<1%");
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

  it("always holds the tallest bar", () => {
    for (const max of [1, 7, 99_999, 3_400_001, 120_000_000]) {
      expect(niceAxis(max, 1).top).toBeGreaterThanOrEqual(max);
    }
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
  it("keeps the top five by tokens and sums the rest into Other", () => {
    const { groups, indexOf } = groupModels(models, "tokens", "Other");
    expect(groups.map((g) => [g.name, g.tokens, g.other])).toEqual([
      ["m1", 700, false],
      ["m2", 600, false],
      ["m3", 500, false],
      ["m4", 400, false],
      ["m5", 300, false],
      ["Other", 350, true],
    ]);
    expect(indexOf("m2")).toBe(1);
    expect(indexOf("m7")).toBe(5);
    expect(indexOf("free")).toBe(5);
    expect(indexOf("unknown")).toBe(-1);
  });

  it("ranks by cost when cost is shown and leaves out models with no cost", () => {
    const { groups } = groupModels(models, "cost", "Other");
    expect(groups.map((g) => g.name)).toEqual(["m2", "m7", "m6", "m5", "m4", "Other"]);
    expect(groups.at(-1)).toMatchObject({ cost: 3, other: true });
  });

  it("has no Other group with five models or fewer", () => {
    const { groups } = groupModels(models.slice(0, 5), "tokens", "Other");
    expect(groups.some((g) => g.other)).toBe(false);
  });
});

describe("bucketSegments", () => {
  it("lays a bucket's models out in group order, tail models in Other", () => {
    const grouping = groupModels(models, "tokens", "Other");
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
    expect(bucketSegments(bucket, grouping, "tokens")).toEqual([100, 0, 0, 0, 0, 50]);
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

  it("asks for today by hour and leaves the range to the server", () => {
    expect(seriesQuery("today", new Date("2026-12-11T20:00:00Z"), "Asia/Seoul")).toEqual({
      bucket: "hour",
      timezone: "Asia/Seoul",
    });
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
