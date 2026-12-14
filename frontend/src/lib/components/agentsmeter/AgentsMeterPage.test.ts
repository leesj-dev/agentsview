// @vitest-environment jsdom
import { fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vite-plus/test";
import AgentsMeterPage from "./AgentsMeterPage.svelte";
import { AgentsMeterStore } from "./agentsmeter.svelte.js";

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const iso = (offsetMs: number) => new Date(Date.now() + offsetMs).toISOString();
const HOUR = 3_600_000;

function limits(source: Record<string, unknown> = {}) {
  return {
    source: {
      enabled: true,
      message: "",
      outcome: "ok",
      refreshing: false,
      schema: "crossbar.limits.v2",
      ...source,
    },
    accounts: [
      {
        account_id: "claude@a",
        provider_kind: "claude",
        display_name: "personal@example.com",
        plan: "Max 20x",
        fetched_at: iso(-60_000),
        observed_at: iso(-60_000),
        stale: false,
        resources: {
          session: {
            kind: "consumption",
            unit: "percent",
            used: 82,
            limit: 100,
            resetsAt: iso(1.2 * HOUR),
            windowSeconds: 18000,
          },
        },
      },
      {
        account_id: "codex@a",
        provider_kind: "codex",
        display_name: "work@example.com",
        plan: "Business",
        fetched_at: iso(-60_000),
        observed_at: iso(-60_000),
        stale: false,
        resources: {
          credits: { kind: "balance", unit: "credits", available: 821 },
        },
      },
    ],
  };
}

function series() {
  const buckets = Array.from({ length: 24 }, (_, hour) => {
    const hh = String(hour).padStart(2, "0");
    const active = hour === 14 || hour === 15;
    return {
      start: `2026-12-11T${hh}:00:00+09:00`,
      tokens: active ? 19_200_000 : 0,
      cost: active ? 20.6 : 0,
      models: active
        ? [
            { model: "opus-synthetic", tokens: 12_000_000, cost: 17 },
            { model: "sonnet-synthetic", tokens: 7_200_000, cost: 3.6 },
          ]
        : [],
    };
  });
  return {
    bucket: "hour",
    from: "2026-12-11",
    to: "2026-12-11",
    timezone: "Asia/Seoul",
    total: { tokens: 38_400_000, cost: 41.2 },
    buckets,
    models: [
      { model: "opus-synthetic", tokens: 24_000_000, cost: 34 },
      { model: "sonnet-synthetic", tokens: 14_400_000, cost: 7.2 },
    ],
    agents: [
      { agent: "claude", tokens: 38_400_000, cost: 41.2 },
      { agent: "codex", tokens: 0, cost: 0 },
    ],
  };
}

interface Backend {
  limits: () => Response;
  refresh: () => Response;
  sync: () => Response;
}

function stubBackend(overrides: Partial<Backend> = {}): void {
  const backend: Backend = {
    limits: () => json(limits()),
    refresh: () => json(limits()),
    sync: () =>
      json({
        remote_hosts: [
          {
            host: "laptop",
            last_sync: new Date(Date.now() - 2.5 * HOUR).toISOString(),
            last_error: "",
          },
        ],
      }),
    ...overrides,
  };
  vi.stubGlobal("fetch", async (input: string) => {
    const path = new URL(input, "http://localhost").pathname;
    if (path === "/api/v1/limits/refresh") return backend.refresh();
    if (path === "/api/v1/limits") return backend.limits();
    if (path === "/api/v1/usage/series") return json(series());
    if (path === "/api/v1/sync/status") return backend.sync();
    return json({}, 404);
  });
}

function stubViewport(wide: boolean): void {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: wide,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
}

describe("AgentsMeterPage", () => {
  beforeEach(() => {
    localStorage.clear();
    stubViewport(false);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("opens on Limits with a card per provider and switches to Tokens", async () => {
    stubBackend();
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });

    expect(screen.getByRole("heading", { name: "agentsmeter", level: 1 })).toBeTruthy();
    expect(await screen.findByRole("region", { name: "Claude limits" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "ChatGPT limits" })).toBeTruthy();
    expect(screen.getByText("82%")).toBeTruthy();
    expect(screen.queryByRole("region", { name: "Tokens" })).toBeNull();

    await fireEvent.click(screen.getByRole("tab", { name: "Tokens" }));
    expect(screen.getByRole("tab", { name: "Tokens" }).getAttribute("aria-selected")).toBe("true");
    expect(await screen.findByText("38.4")).toBeTruthy();
    expect(screen.getByText("estimated cost")).toBeTruthy();
    const card = screen.getByRole("region", { name: "Tokens" });
    expect(card.querySelector(".small")!.textContent).toBe("$41.20");
    expect(screen.queryByRole("region", { name: "Claude limits" })).toBeNull();
  });

  it("opens on Tokens when the address asks for it", async () => {
    stubBackend();
    window.history.replaceState(null, "", "/agentsmeter?tab=tokens");
    try {
      render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
      expect(screen.getByRole("tab", { name: "Tokens" }).getAttribute("aria-selected")).toBe(
        "true",
      );
      expect(await screen.findByText("38.4")).toBeTruthy();
    } finally {
      window.history.replaceState(null, "", "/");
    }
  });

  it("swaps the whole Tokens tab to cost, including the model list and tooltip", async () => {
    stubBackend();
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    await fireEvent.click(screen.getByRole("tab", { name: "Tokens" }));
    await screen.findByText("38.4");

    expect(screen.queryByRole("status")).toBeNull();
    await fireEvent.mouseEnter(screen.getByRole("button", { name: "15:00 – 16:00, 19.2M" }));
    const tip = screen.getByRole("status");
    expect(within(tip).getByText("15:00 – 16:00")).toBeTruthy();
    expect(within(tip).getByText("19.2M")).toBeTruthy();
    expect(within(tip).getByText("Opus synthetic")).toBeTruthy();

    await fireEvent.click(screen.getByRole("button", { name: "Cost" }));
    expect(screen.getByText("$41")).toBeTruthy();
    expect(screen.getByText(".20")).toBeTruthy();
    expect(within(screen.getByRole("status")).getByText("$20.60")).toBeTruthy();
    const models = screen.getByRole("region", { name: "By model" });
    expect(within(models).getByText("$34.00")).toBeTruthy();
    expect(within(models).getByText("82.5%")).toBeTruthy();
  });

  it("selects another hour from its bar and fades the rest", async () => {
    stubBackend();
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    await fireEvent.click(screen.getByRole("tab", { name: "Tokens" }));
    await screen.findByText("38.4");

    const bar = screen.getByRole("button", { name: "14:00 – 15:00, 19.2M" });
    await fireEvent.click(bar);
    expect(within(screen.getByRole("status")).getByText("14:00 – 15:00")).toBeTruthy();
    const other = screen.getByRole("button", { name: "15:00 – 16:00, 19.2M" });
    expect(other.classList.contains("faded")).toBe(true);
    expect(bar.classList.contains("faded")).toBe(false);

    await fireEvent.mouseLeave(bar.closest('[role="group"]')!);
    expect(screen.queryByRole("status")).toBeNull();
    expect(other.classList.contains("faded")).toBe(false);
  });

  it("lays out a populated bar in a separate stack inside its button", async () => {
    stubBackend();
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    await fireEvent.click(screen.getByRole("tab", { name: "Tokens" }));

    const bar = await screen.findByRole("button", { name: "14:00 – 15:00, 19.2M" });
    const stack = bar.querySelector(".bar-stack");
    expect(stack?.getAttribute("aria-hidden")).toBe("true");
    expect(stack?.querySelectorAll(":scope > .seg-fill")).toHaveLength(2);
  });

  it("names the laptop and how long ago its history synced", async () => {
    stubBackend();
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    await fireEvent.click(screen.getByRole("tab", { name: "Tokens" }));
    expect(await screen.findByText("laptop history synced 2 h ago")).toBeTruthy();
  });

  it("omits the synced line when no remote host has synced", async () => {
    stubBackend({ sync: () => json({ remote_hosts: [] }) });
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    await fireEvent.click(screen.getByRole("tab", { name: "Tokens" }));
    await screen.findByText("38.4");
    expect(screen.queryByText(/history synced/)).toBeNull();
  });

  it("tells the user to set [limits] command when the source is off", async () => {
    const off = { ...limits({ enabled: false, outcome: "off" }), accounts: [] };
    stubBackend({ limits: () => json(off), refresh: () => json(off) });
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    expect(await screen.findByText(/Set \[limits\] command/)).toBeTruthy();
    expect(screen.queryByRole("region", { name: /limits$/ })).toBeNull();
  });

  it("shows a failed command with its detail and a quiet refresh error, keeping old readings", async () => {
    const failed = limits({
      outcome: "failed",
      message: "exit status 3",
      refresh_error: "refresh timed out",
    });
    stubBackend({ limits: () => json(failed), refresh: () => json(failed) });
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    expect(await screen.findByText(/The limits command failed.*exit status 3/)).toBeTruthy();
    expect(screen.getByText("Refresh command failed: refresh timed out")).toBeTruthy();
    expect(screen.getByRole("region", { name: "Claude limits" })).toBeTruthy();
  });

  it("asks for the auth token when the daemon answers 401", async () => {
    const denied = () => json({ error: "unauthorized" }, 401);
    stubBackend({ limits: denied, refresh: denied, sync: denied });
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    expect(await screen.findByText("Authentication required")).toBeTruthy();
    expect(screen.queryByRole("tablist")).not.toBeNull();
    expect(screen.queryByRole("region", { name: "Claude limits" })).toBeNull();
  });

  it("refreshes everything from Refresh all", async () => {
    let refreshes = 0;
    stubBackend({
      refresh: () => {
        refreshes++;
        return json(limits());
      },
    });
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    await screen.findByRole("region", { name: "Claude limits" });
    await waitFor(() => expect(refreshes).toBe(1));
    await fireEvent.click(screen.getByRole("button", { name: "Refresh all" }));
    await waitFor(() => expect(refreshes).toBe(2));
  });

  it("shows Tokens and Limits side by side without tabs on a wide screen", async () => {
    stubViewport(true);
    stubBackend();
    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    expect(await screen.findByRole("region", { name: "Claude limits" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "Tokens" })).toBeTruthy();
    expect(screen.queryByRole("tablist")).toBeNull();
    expect(await screen.findByText("laptop history synced 2 h ago")).toBeTruthy();
  });

  it("drills into a day from 7d and steps between days with < and >", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-11T20:00:00Z")); // 2026-12-12 in Asia/Seoul
    stubViewport(true);
    const dailySeries = {
      bucket: "day",
      from: "2026-12-06",
      to: "2026-12-12",
      timezone: "Asia/Seoul",
      total: { tokens: 1000, cost: 1 },
      buckets: Array.from({ length: 7 }, (_, i) => ({
        start: `2026-12-${String(6 + i).padStart(2, "0")}T00:00:00+09:00`,
        tokens: 100,
        cost: 0.1,
        models: [{ model: "opus-synthetic", tokens: 100, cost: 0.1 }],
      })),
      models: [{ model: "opus-synthetic", tokens: 700, cost: 0.7 }],
      agents: [{ agent: "claude", tokens: 700, cost: 0.7 }],
    };
    vi.stubGlobal("fetch", async (input: string) => {
      const url = new URL(input, "http://localhost");
      if (url.pathname === "/api/v1/limits/refresh") return json(limits());
      if (url.pathname === "/api/v1/limits") return json(limits());
      if (url.pathname === "/api/v1/sync/status") return json({ remote_hosts: [] });
      if (url.pathname === "/api/v1/usage/series") {
        return json(url.searchParams.get("bucket") === "day" ? dailySeries : series());
      }
      return json({}, 404);
    });

    render(AgentsMeterPage, { store: new AgentsMeterStore("Asia/Seoul") });
    await fireEvent.click(await screen.findByRole("button", { name: "7 days" }));
    const dayChart = await screen.findByRole("group", { name: "Usage by day" });
    const dayBars = within(dayChart).getAllByRole("button");
    // Click the last bar (2026-12-12 = Today)
    await fireEvent.click(dayBars[6]!);
    expect(await screen.findByText("Today")).toBeTruthy();
    const nextBtn = screen.getByRole("button", { name: "Next day" }) as HTMLButtonElement;
    expect(nextBtn.disabled).toBe(true);

    await fireEvent.click(screen.getByRole("button", { name: "Previous day" }));
    expect(await screen.findByText("Yesterday")).toBeTruthy();
    expect(nextBtn.disabled).toBe(false);

    await fireEvent.click(screen.getByRole("button", { name: "Previous day" }));
    expect(await screen.findByText("2026/12/10 Thu")).toBeTruthy();

    await fireEvent.click(screen.getByRole("button", { name: "Back to days" }));
    expect(screen.queryByRole("button", { name: "Previous day" })).toBeNull();
    vi.useRealTimers();
  });
});
