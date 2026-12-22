// @vitest-environment jsdom
import { fireEvent, render, screen, within } from "@testing-library/svelte";
import { afterEach, describe, expect, it, vi } from "vite-plus/test";
import type { LimitHistoryResponse } from "../../api/generated/index.js";
import { buildProviders } from "./limits.js";
import LimitsCard from "./LimitsCard.svelte";

const readings: LimitHistoryResponse = {
  window_seconds: 604800,
  usage: "available",
  slots: [
    { start: "2026-12-21T00:00:00Z", end: "2026-12-21T12:00:00Z", percent: 60 },
    { start: "2026-12-21T12:00:00Z", end: "2026-12-22T00:00:00Z" },
    { start: "2026-12-22T00:00:00Z", end: "2026-12-22T12:00:00Z", percent: 20 },
  ],
  windows: [
    {
      start: "2026-12-14T15:00:00Z",
      resets_at: "2026-12-21T15:00:00Z",
      read_at: "2026-12-21T11:00:00Z",
      percent: 60,
      current: false,
    },
    {
      start: "2026-12-21T15:00:00Z",
      resets_at: "2026-12-28T15:00:00Z",
      read_at: "2026-12-22T09:00:00Z",
      percent: 20,
      current: true,
    },
  ],
};

const amounts = [
  { tokens: 90_000_000, cost: 120 },
  { tokens: 12_000_000, cost: 30 },
];
const withUsage: LimitHistoryResponse = {
  ...readings,
  usage: "included",
  slots: [
    { ...readings.slots[0]!, usage: amounts[0]! },
    readings.slots[1]!,
    { ...readings.slots[2]!, usage: amounts[1]! },
  ],
  windows: readings.windows.map((window, i) => ({ ...window, usage: amounts[i]! })),
};

function stubHistory(first: LimitHistoryResponse, second?: LimitHistoryResponse): URL[] {
  const calls: URL[] = [];
  vi.stubGlobal("fetch", async (input: string) => {
    const url = new URL(input, "http://localhost");
    calls.push(url);
    const body = url.searchParams.get("usage") === "true" ? second : first;
    return new Response(JSON.stringify(body), {
      headers: { "Content-Type": "application/json" },
    });
  });
  return calls;
}

function renderCard(): void {
  const [provider] = buildProviders(
    [
      {
        account_id: "claude@a",
        provider_kind: "claude",
        display_name: "me@example.com",
        fetched_at: "2026-12-22T09:00:00Z",
        observed_at: "2026-12-22T09:00:00Z",
        stale: false,
        resources: { weekly: { kind: "consumption", unit: "percent", used: 20, limit: 100 } },
      },
    ],
    Date.parse("2026-12-22T09:01:00Z"),
  );
  render(LimitsCard, { provider: provider!, timezone: "UTC" });
}

const toggle = () => screen.getByRole("button", { name: "Weekly history" });

afterEach(() => vi.unstubAllGlobals());

describe("limit history", () => {
  it("opens under its row and shows what each window cost", async () => {
    const calls = stubHistory(readings, withUsage);
    renderCard();
    expect(calls).toHaveLength(0);
    await fireEvent.click(toggle());

    const table = await screen.findByRole("table");
    await screen.findByRole("button", { name: "Cost" });
    const rows = within(table).getAllByRole("row").slice(1);
    const cells = (row: HTMLElement) => [...row.children].map((cell) => cell.textContent);
    // Newest first.
    expect(cells(rows[0]!)).toEqual(["Dec 21 – Dec 28", "20%", "12.0M", "$30.00", "$1.50"]);
    expect(cells(rows[1]!)).toEqual(["Dec 14 – Dec 21", "60%", "90.0M", "$120.00", "$2.00"]);
    expect(calls.map((url) => url.searchParams.get("account_id"))).toEqual([
      "claude@a",
      "claude@a",
    ]);
    expect(calls[0]!.searchParams.get("resource")).toBe("weekly");

    await fireEvent.click(toggle());
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("switches the bars between percent and cost, and keeps gaps apart from zero", async () => {
    stubHistory(readings, withUsage);
    renderCard();
    await fireEvent.click(toggle());
    expect(await screen.findByRole("button", { name: "Dec 21, 00:00 – 12:00, 60%" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Dec 21, 12:00 – 24:00, no reading" })).toBeTruthy();

    await fireEvent.click(await screen.findByRole("button", { name: "Cost" }));
    expect(screen.getByRole("button", { name: "Dec 21, 00:00 – 12:00, $120.00" })).toBeTruthy();
  });

  it("says why tokens and cost are missing and does not ask for them", async () => {
    const calls = stubHistory({ ...readings, usage: "multiple_accounts" });
    renderCard();
    await fireEvent.click(toggle());
    expect(await screen.findByText(/which of this provider's accounts/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Cost" })).toBeNull();
    expect(calls).toHaveLength(1);
  });
});
