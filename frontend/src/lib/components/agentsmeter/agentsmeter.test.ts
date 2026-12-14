// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vite-plus/test";
import { setAuthToken } from "../../api/runtime.js";
import { AgentsMeterStore, latestRemoteSync } from "./agentsmeter.svelte.js";

type Responder = (url: URL, init: RequestInit | undefined) => Response | Promise<Response>;

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const limitsBody = (marker: string) => ({
  source: { enabled: true, message: "", outcome: "ok", refreshing: false, schema: "x" },
  accounts: [
    {
      account_id: "claude",
      provider_kind: "claude",
      display_name: marker,
      fetched_at: "2026-12-11T00:00:00Z",
      observed_at: "2026-12-11T00:00:00Z",
      stale: false,
      resources: {},
    },
  ],
});

const seriesBody = {
  bucket: "hour",
  buckets: [],
  models: [],
  agents: [],
  total: { tokens: 0, cost: 0 },
};
const syncBody = { remote_hosts: [] };

describe("latestRemoteSync", () => {
  it("picks the host that synced most recently and ignores hosts that never synced", () => {
    const host = latestRemoteSync([
      { host: "old", last_sync: "2026-12-10T08:00:00Z", last_error: "" },
      { host: "never", last_sync: "", last_error: "unreachable" },
      { host: "new", last_sync: "2026-12-11T08:00:00Z", last_error: "" },
    ]);
    expect(host?.host).toBe("new");
  });

  it("is undefined when no host has synced", () => {
    expect(latestRemoteSync([{ host: "never", last_sync: "", last_error: "" }])).toBeUndefined();
    expect(latestRemoteSync([])).toBeUndefined();
  });
});

describe("AgentsMeterStore", () => {
  let requests: { method: string; url: URL; auth: string | null }[];
  let responder: Responder;

  beforeEach(() => {
    requests = [];
    localStorage.clear();
    vi.stubGlobal("fetch", async (input: string, init?: RequestInit) => {
      const url = new URL(input, "http://localhost");
      requests.push({
        method: init?.method ?? "GET",
        url,
        auth: new Headers(init?.headers).get("Authorization"),
      });
      return responder(url, init);
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("open() reads stored data and runs one refresh, and the refresh result wins a race", async () => {
    let releaseGet!: () => void;
    const getHeld = new Promise<void>((resolve) => (releaseGet = resolve));
    responder = async (url) => {
      if (url.pathname === "/api/v1/limits/refresh") {
        return json(limitsBody("refreshed"));
      }
      if (url.pathname === "/api/v1/limits") {
        await getHeld;
        return json(limitsBody("stored"));
      }
      if (url.pathname === "/api/v1/usage/series") return json(seriesBody);
      return json(syncBody);
    };
    const store = new AgentsMeterStore("Asia/Seoul");
    const opening = store.open();
    await vi.waitFor(() => expect(store.limits?.accounts[0]?.display_name).toBe("refreshed"));
    releaseGet();
    await opening;
    expect(store.limits?.accounts[0]?.display_name).toBe("refreshed");
    const refreshes = requests.filter((r) => r.method === "POST");
    expect(refreshes).toHaveLength(1);
    expect(refreshes[0]!.url.searchParams.get("timezone")).toBe("Asia/Seoul");
  });

  it("shows stored limits as soon as they arrive, while the refresh is still running", async () => {
    let releasePost!: () => void;
    const postHeld = new Promise<void>((resolve) => (releasePost = resolve));
    responder = async (url) => {
      if (url.pathname === "/api/v1/limits/refresh") {
        await postHeld;
        return json(limitsBody("refreshed"));
      }
      if (url.pathname === "/api/v1/limits") return json(limitsBody("stored"));
      if (url.pathname === "/api/v1/usage/series") return json(seriesBody);
      return json(syncBody);
    };
    const store = new AgentsMeterStore("UTC");
    const opening = store.open();
    await vi.waitFor(() => expect(store.limits?.accounts[0]?.display_name).toBe("stored"));
    expect(store.refreshing).toBe(true);
    releasePost();
    await opening;
    expect(store.limits?.accounts[0]?.display_name).toBe("refreshed");
    expect(store.refreshing).toBe(false);
  });

  it("asks for a token after a 401 and sends the stored token on later reads", async () => {
    responder = () => json({ error: "unauthorized" }, 401);
    const store = new AgentsMeterStore("UTC");
    await store.loadLimits();
    expect(store.needsAuth).toBe(true);

    setAuthToken("synthetic-token");
    responder = () => json(limitsBody("ok"));
    await store.loadLimits();
    expect(requests.at(-1)!.auth).toBe("Bearer synthetic-token");
  });

  it("queries last 24h by trailing hours, 7 and 30 days by day, and drills into a day", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-12-11T20:00:00Z"));
    responder = () => json(seriesBody);
    const store = new AgentsMeterStore("Asia/Seoul");
    await store.loadSeries();
    await store.setPeriod("7d");
    await store.selectDay("2026-12-10");
    await store.stepDay(1);
    await store.stepDay(1);
    await store.stepDay(1); // clamped at today (2026-12-12)
    await store.setPeriod("30d");
    const queries = requests.map((r) => Object.fromEntries(r.url.searchParams));
    expect(queries).toEqual([
      { bucket: "hour", hours: "24", timezone: "Asia/Seoul" },
      { bucket: "day", from: "2026-12-06", to: "2026-12-12", timezone: "Asia/Seoul" },
      { bucket: "hour", from: "2026-12-10", to: "2026-12-10", timezone: "Asia/Seoul" },
      { bucket: "hour", from: "2026-12-06", to: "2026-12-12", timezone: "Asia/Seoul" },
      { bucket: "hour", from: "2026-12-11", to: "2026-12-11", timezone: "Asia/Seoul" },
      { bucket: "hour", from: "2026-12-12", to: "2026-12-12", timezone: "Asia/Seoul" },
      { bucket: "day", from: "2026-11-13", to: "2026-12-12", timezone: "Asia/Seoul" },
    ]);
  });

  it("keeps the newest period's data when an older request finishes last", async () => {
    let releaseFirst!: () => void;
    const firstHeld = new Promise<void>((resolve) => (releaseFirst = resolve));
    responder = async (url) => {
      if (url.searchParams.get("bucket") === "hour") {
        await firstHeld;
        return json({ ...seriesBody, bucket: "hour" });
      }
      return json({ ...seriesBody, bucket: "day" });
    };
    const store = new AgentsMeterStore("UTC");
    const first = store.loadSeries();
    await store.setPeriod("7d");
    releaseFirst();
    await first;
    expect(store.series?.bucket).toBe("day");
  });

  it("reports the most recent remote sync", async () => {
    responder = () =>
      json({
        remote_hosts: [
          { host: "laptop", last_sync: "2026-12-11T08:00:00Z", last_error: "" },
          { host: "desktop", last_sync: "2026-12-11T06:00:00Z", last_error: "" },
        ],
      });
    const store = new AgentsMeterStore("UTC");
    await store.loadSync();
    expect(store.syncHost?.host).toBe("laptop");
  });

  it("refreshAll runs the refresh and rereads the series and sync status", async () => {
    responder = (url) => {
      if (url.pathname === "/api/v1/limits/refresh") return json(limitsBody("refreshed"));
      if (url.pathname === "/api/v1/usage/series") return json(seriesBody);
      return json(syncBody);
    };
    const store = new AgentsMeterStore("UTC");
    await store.refreshAll();
    expect(requests.map((r) => `${r.method} ${r.url.pathname}`).sort()).toEqual([
      "GET /api/v1/sync/status",
      "GET /api/v1/usage/series",
      "POST /api/v1/limits/refresh",
    ]);
  });

  it("switchAccount() posts the account and shows the limits the switch returns", async () => {
    let body: unknown;
    responder = async (url, init) => {
      if (url.pathname === "/api/v1/limits/switch") {
        body = JSON.parse(String(init?.body));
        return json(limitsBody("switched"));
      }
      return json(limitsBody("stored"));
    };
    const store = new AgentsMeterStore("Asia/Seoul");

    await store.switchAccount("claude@bbbb2222");

    expect(body).toEqual({ account_id: "claude@bbbb2222" });
    const post = requests.find((r) => r.url.pathname === "/api/v1/limits/switch")!;
    expect(post.url.searchParams.get("timezone")).toBe("Asia/Seoul");
    expect(store.limits?.accounts[0]?.display_name).toBe("switched");
    expect(store.switchingAccount).toBeNull();
    expect(store.switchError).toBeNull();
  });

  it("switchAccount() keeps the refusal for its account", async () => {
    responder = async () => json({ error: "Close the Codex session running in a terminal first." }, 422);
    const store = new AgentsMeterStore("UTC");

    await store.switchAccount("codex@aaaa1111");

    expect(store.switchError).toEqual({
      accountId: "codex@aaaa1111",
      message: "Close the Codex session running in a terminal first.",
    });
    expect(store.switchingAccount).toBeNull();
  });
});
