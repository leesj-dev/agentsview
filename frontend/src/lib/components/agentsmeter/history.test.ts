import { describe, expect, it } from "vite-plus/test";
import type { LimitHistorySlot, LimitHistoryWindow } from "../../api/generated/index.js";
import {
  costPerPercent,
  historyAxis,
  historyXLabels,
  resetMarks,
  slotLabel,
  slotValue,
  windowLabel,
} from "./history.js";

const slot = (start: string, end: string, extra: Partial<LimitHistorySlot> = {}) => ({
  start: `2026-12-${start}:00+09:00`,
  end: `2026-12-${end}:00+09:00`,
  ...extra,
});

const limitWindow = (extra: Partial<LimitHistoryWindow>): LimitHistoryWindow => ({
  read_at: "2026-12-20T10:00:00+09:00",
  percent: 40,
  current: false,
  ...extra,
});

describe("slots", () => {
  it("tells a reading of zero from a slot nothing was read in", () => {
    const read = slot("22T00:00", "22T12:00", { percent: 0 });
    expect(slotValue(read, "percent")).toBe(0);
    expect(slotValue(slot("22T00:00", "22T12:00"), "percent")).toBeUndefined();
    expect(slotValue(read, "cost")).toBeUndefined();
  });

  it("labels the half day in the server's timezone", () => {
    expect(slotLabel(slot("22T12:00", "23T00:00"))).toBe("Dec 22, 12:00 – 24:00");
  });

  it("keeps the percent axis at 100 unless usage goes past it", () => {
    expect(historyAxis([slot("22T00:00", "22T12:00", { percent: 7 })], "percent")).toEqual({
      top: 100,
      ticks: [100, 50, 0],
    });
    const over = historyAxis([slot("22T00:00", "22T12:00", { percent: 130 })], "percent");
    expect(over.top).toBeGreaterThanOrEqual(130);
  });

  it("puts dates under weekly windows and clock times under short ones", () => {
    const slots = [0, 1, 2, 3, 4].map((i) => slot(`1${i}T09:00`, `1${i}T10:00`));
    expect(historyXLabels(slots, true)).toEqual(["Dec 10", "Dec 11", "Dec 12", "Dec 13", "Dec 14"]);
    expect(historyXLabels(slots, false)[0]).toBe("09:00");
  });
});

describe("resetMarks", () => {
  it("places window starts by time and drops those outside the chart", () => {
    const slots = [slot("20T00:00", "20T12:00"), slot("21T12:00", "22T00:00")];
    const marks = resetMarks(slots, [
      limitWindow({ start: "2026-12-13T09:00:00+09:00" }),
      limitWindow({ start: "2026-12-20T12:00:00+09:00" }),
      limitWindow({}),
    ]);
    expect(marks).toEqual([25]);
  });
});

describe("windowLabel", () => {
  const first = limitWindow({
    start: "2026-12-14T09:00:00+09:00",
    resets_at: "2026-12-21T09:00:00+09:00",
  });

  it("spans the window's start and reset", () => {
    expect(windowLabel([first], 0, true)).toBe("Dec 14 – Dec 21");
  });

  it("ends a window cut short by an early reset where the next begins", () => {
    const next = limitWindow({
      start: "2026-12-18T15:00:00+09:00",
      resets_at: "2026-12-25T15:00:00+09:00",
    });
    expect(windowLabel([first, next], 0, true)).toBe("Dec 14 – Dec 18");
    expect(windowLabel([first, next], 1, true)).toBe("Dec 18 – Dec 25");
  });

  it("shows clock times for a short window", () => {
    const short = limitWindow({
      start: "2026-12-22T09:00:00+09:00",
      resets_at: "2026-12-22T14:00:00+09:00",
    });
    expect(windowLabel([short], 0, false)).toBe("Dec 22, 09:00 – 14:00");
  });

  it("falls back to the last reading's day without a reset time", () => {
    expect(windowLabel([limitWindow({})], 0, true)).toBe("Dec 20");
  });
});

describe("costPerPercent", () => {
  it.each([
    [40, 20, 0.5],
    [5, 20, 4],
    [4, 20, undefined],
    [0, 0, undefined],
  ])("%s%% for $%s is %s", (percent, cost, want) => {
    expect(costPerPercent(limitWindow({ percent, usage: { tokens: 1, cost } }))).toBe(want);
  });

  it("has no rate without recorded usage", () => {
    expect(costPerPercent(limitWindow({ percent: 40 }))).toBeUndefined();
  });
});
