// State for the agentsmeter page: plan limits, the token series for the
// chosen period and how fresh the laptop's synced history is. Reads show as
// soon as they arrive; the refresh that asks the limits command for new data
// runs beside them and replaces the limits when it finishes.

import {
  LimitsService,
  SyncService,
  UsageService,
  type LimitsResponse,
  type RemoteHostStatus,
  type UsageSeriesResponse,
} from "../../api/generated/index.js";
import { ApiError, generatedErrorMessage } from "../../api/runtime.js";
import { addDays, dateInZone, metricValue, percentile, seriesQuery, type Metric, type Period } from "./tokens.js";

/** Reads older than this are fetched again when the page becomes visible. */
export const VISIBLE_REFETCH_MS = 60_000;

/** The remote host synced most recently, or undefined when none has synced. */
export function latestRemoteSync(hosts: RemoteHostStatus[]): RemoteHostStatus | undefined {
  let best: RemoteHostStatus | undefined;
  let bestAt = Number.NEGATIVE_INFINITY;
  for (const host of hosts) {
    const at = Date.parse(host.last_sync);
    if (!Number.isNaN(at) && at > bestAt) {
      best = host;
      bestAt = at;
    }
  }
  return best;
}

export class AgentsMeterStore {
  limits: LimitsResponse | null = $state(null);
  limitsError: string | null = $state(null);
  /** The account a switch is signing its coding agent in to. */
  switchingAccount: string | null = $state(null);
  /** The last switch's failure, and the account it was for. */
  switchError: { accountId: string; message: string } | null = $state(null);
  /** The refresh endpoint is running. */
  refreshing = $state(false);

  period: Period = $state("24h");
  focusDay: string | null = $state(null);
  metric: Metric = $state("tokens");
  series: UsageSeriesResponse | null = $state(null);
  seriesPeriod: Period = $state("24h");
  seriesIsFocus: boolean = $state(false);
  focusBaseValue: { tokens: number; cost: number } = $state({ tokens: 0, cost: 0 });
  seriesError: string | null = $state(null);
  seriesLoading = $state(false);

  syncHost: RemoteHostStatus | null = $state(null);
  needsAuth = $state(false);

  readonly timezone: string;
  #seriesRequest = 0;
  #limitsReadVersion = 0;
  #lastLoadedAt = 0;
  #dailySeries: UsageSeriesResponse | null = null;
  #focusScaleKey: string | null = null;
  #hourlyCache = new Map<string, UsageSeriesResponse>();

  constructor(timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC") {
    this.timezone = timezone;
  }

  #noteFailure(error: unknown): string {
    if (error instanceof ApiError && error.status === 401) this.needsAuth = true;
    return generatedErrorMessage(error);
  }

  async loadLimits(): Promise<void> {
    const version = this.#limitsReadVersion;
    try {
      const response = await LimitsService.getApiV1Limits({ timezone: this.timezone });
      // A refresh that finished while this read was in flight is newer.
      if (version !== this.#limitsReadVersion) return;
      this.limits = response;
      this.limitsError = null;
    } catch (error) {
      if (version !== this.#limitsReadVersion) return;
      this.limitsError = this.#noteFailure(error);
    }
  }

  /**
   * Signs the account's coding agent on the limits machine in to it, then
   * shows the limits the switch returns. One switch runs at a time.
   */
  async switchAccount(accountId: string): Promise<void> {
    if (this.switchingAccount !== null) return;
    this.switchingAccount = accountId;
    this.switchError = null;
    try {
      const response = await LimitsService.postApiV1LimitsSwitch(
        { account_id: accountId },
        { timezone: this.timezone },
      );
      this.#limitsReadVersion++;
      this.limits = response;
    } catch (error) {
      this.switchError = { accountId, message: this.#noteFailure(error) };
    } finally {
      this.switchingAccount = null;
    }
  }

  /** Runs the limits command once more and replaces the limits with its result. */
  async refreshLimits(): Promise<void> {
    if (this.refreshing) return;
    this.refreshing = true;
    try {
      const response = await LimitsService.postApiV1LimitsRefresh({ timezone: this.timezone });
      this.#limitsReadVersion++;
      this.limits = response;
      this.limitsError = null;
    } catch (error) {
      this.limitsError = this.#noteFailure(error);
    } finally {
      this.refreshing = false;
    }
  }

  #peakDayFor(metric: Metric): string | null {
    if (!this.#dailySeries) return null;
    let bestDay: string | null = null;
    let bestVal = 0;
    for (const bucket of this.#dailySeries.buckets) {
      const val = metricValue(bucket, metric);
      if (val > bestVal) {
        bestVal = val;
        bestDay = bucket.start.slice(0, 10);
      }
    }
    return bestDay;
  }

  #updateFocusBase(responses: readonly UsageSeriesResponse[]): void {
    const tokenVals: number[] = [];
    const costVals: number[] = [];
    for (const res of responses) {
      for (const bucket of res.buckets) {
        if (bucket.tokens > 0) tokenVals.push(bucket.tokens);
        if (bucket.cost > 0) costVals.push(bucket.cost);
      }
    }
    this.focusBaseValue = {
      tokens: percentile(tokenVals, 0.95),
      cost: percentile(costVals, 0.95),
    };
  }

  async #syncFocusScale(request: number): Promise<void> {
    if (!this.focusDay) return;
    const daily = this.#dailySeries;
    const key = daily ? `${this.period}:${daily.from}:${daily.to}` : this.period;
    if (this.#focusScaleKey === key) return;

    const today = dateInZone(new Date(), this.timezone);
    const weekFrom = addDays(today, -6);
    const fetches: Promise<UsageSeriesResponse>[] = [
      UsageService.getApiV1UsageSeries({
        bucket: "hour",
        from: weekFrom,
        to: today,
        timezone: this.timezone,
      }),
    ];
    if (this.period === "30d") {
      const extraDays = new Set<string>();
      for (const m of ["tokens", "cost"] as const) {
        const peakDay = this.#peakDayFor(m);
        if (peakDay && peakDay < weekFrom && peakDay !== this.focusDay) {
          const cached = this.#hourlyCache.get(peakDay);
          if (!cached) extraDays.add(peakDay);
        }
      }
      for (const day of extraDays) {
        fetches.push(
          UsageService.getApiV1UsageSeries(seriesQuery(this.period, new Date(), this.timezone, day)),
        );
      }
    }
    try {
      const results = await Promise.all(fetches);
      if (request !== this.#seriesRequest) return;
      this.#updateFocusBase(results);
      this.#focusScaleKey = key;
    } catch {
      if (this.series) this.#updateFocusBase([this.series]);
    }
  }

  async loadSeries(): Promise<void> {
    const request = ++this.#seriesRequest;
    this.seriesLoading = true;
    try {
      const response = await UsageService.getApiV1UsageSeries(
        seriesQuery(this.period, new Date(), this.timezone, this.focusDay),
      );
      if (request !== this.#seriesRequest) return;
      this.series = response;
      this.seriesPeriod = this.period;
      this.seriesIsFocus = this.focusDay !== null;
      this.seriesError = null;
      if (!this.focusDay) {
        this.#dailySeries = this.period === "24h" ? null : response;
        this.#focusScaleKey = null;
        this.focusBaseValue = { tokens: 0, cost: 0 };
      } else {
        this.#hourlyCache.set(this.focusDay, response);
        await this.#syncFocusScale(request);
      }
    } catch (error) {
      if (request !== this.#seriesRequest) return;
      this.seriesError = this.#noteFailure(error);
    } finally {
      if (request === this.#seriesRequest) this.seriesLoading = false;
    }
  }

  async loadSync(): Promise<void> {
    try {
      const status = await SyncService.getApiV1SyncStatus();
      this.syncHost = latestRemoteSync(status.remote_hosts) ?? null;
    } catch (error) {
      // The synced-at line is a nicety: a failure only drops the line,
      // except an expired login, which every other read reports too.
      this.#noteFailure(error);
      this.syncHost = null;
    }
  }

  /**
   * Page open: show what is stored right away and, beside it, ask the limits
   * command for fresh readings.
   */
  async open(): Promise<void> {
    this.#lastLoadedAt = Date.now();
    await Promise.all([
      this.loadLimits(),
      this.loadSeries(),
      this.loadSync(),
      this.refreshLimits(),
    ]);
  }

  /** "Refresh all": new limits readings and the token series again. */
  async refreshAll(): Promise<void> {
    this.#lastLoadedAt = Date.now();
    this.#hourlyCache.clear();
    await Promise.all([this.refreshLimits(), this.loadSeries(), this.loadSync()]);
  }

  /** Returning to the page re-reads stored data when it has gone stale. */
  async onVisible(): Promise<void> {
    if (Date.now() - this.#lastLoadedAt < VISIBLE_REFETCH_MS) return;
    this.#lastLoadedAt = Date.now();
    this.#hourlyCache.clear();
    await Promise.all([this.loadLimits(), this.loadSeries(), this.loadSync()]);
  }

  async setPeriod(period: Period): Promise<void> {
    if (period === this.period && this.focusDay === null) return;
    this.period = period;
    this.focusDay = null;
    await this.loadSeries();
  }

  async selectDay(day: string | null): Promise<void> {
    if (day === this.focusDay) return;
    this.focusDay = day;
    await this.loadSeries();
  }

  async stepDay(delta: number): Promise<void> {
    if (!this.focusDay) return;
    const next = addDays(this.focusDay, delta);
    const today = dateInZone(new Date(), this.timezone);
    if (next > today) return;
    await this.selectDay(next);
  }

  setMetric(metric: Metric): void {
    this.metric = metric;
  }
}
