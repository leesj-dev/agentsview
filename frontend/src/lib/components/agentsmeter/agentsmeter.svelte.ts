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
import { addDays, dateInZone, metricValue, seriesQuery, type Metric, type Period } from "./tokens.js";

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
  /** The refresh endpoint is running. */
  refreshing = $state(false);

  period: Period = $state("24h");
  focusDay: string | null = $state(null);
  metric: Metric = $state("tokens");
  series: UsageSeriesResponse | null = $state(null);
  peakSeries: UsageSeriesResponse | null = $state(null);
  seriesError: string | null = $state(null);
  seriesLoading = $state(false);

  syncHost: RemoteHostStatus | null = $state(null);
  needsAuth = $state(false);

  readonly timezone: string;
  #seriesRequest = 0;
  #limitsReadVersion = 0;
  #lastLoadedAt = 0;
  #dailySeries: UsageSeriesResponse | null = null;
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

  async #syncPeakSeries(request: number): Promise<void> {
    if (!this.focusDay) {
      this.peakSeries = null;
      return;
    }
    const peakDay = this.#peakDayFor(this.metric);
    if (!peakDay) {
      this.peakSeries = null;
      return;
    }
    if (peakDay === this.focusDay && this.series) {
      this.peakSeries = this.series;
      return;
    }
    const cached = this.#hourlyCache.get(peakDay);
    if (cached) {
      this.peakSeries = cached;
      return;
    }
    try {
      const response = await UsageService.getApiV1UsageSeries(
        seriesQuery(this.period, new Date(), this.timezone, peakDay),
      );
      if (request !== this.#seriesRequest) return;
      this.#hourlyCache.set(peakDay, response);
      this.peakSeries = response;
    } catch {
      if (request === this.#seriesRequest) this.peakSeries = null;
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
      this.seriesError = null;
      if (!this.focusDay) {
        this.#dailySeries = this.period === "24h" ? null : response;
        this.peakSeries = null;
      } else {
        this.#hourlyCache.set(this.focusDay, response);
        await this.#syncPeakSeries(request);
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
    if (this.focusDay) {
      void this.#syncPeakSeries(this.#seriesRequest);
    }
  }
}
