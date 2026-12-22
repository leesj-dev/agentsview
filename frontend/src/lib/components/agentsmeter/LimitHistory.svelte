<!--
  The history that opens under a limit: its stored readings as bars, falling
  back to zero at each reset, shown as percent used or as the tokens or cost
  recorded up to each reading. Below it, a row per window with what 1% of the
  limit cost. The chart shows first; tokens and cost follow when the slower
  read of recorded usage finishes.
-->
<script lang="ts">
  import { LimitsService, type LimitHistoryResponse } from "../../api/generated/index.js";
  import { generatedErrorMessage } from "../../api/runtime.js";
  import { m } from "../../i18n/index.js";
  import SegGroup from "./SegGroup.svelte";
  import {
    costPerPercent,
    formatHistoryValue,
    historyAxis,
    historyXLabels,
    isWeekly,
    resetMarks,
    slotLabel,
    slotValue,
    windowLabel,
    type HistoryMetric,
  } from "./history.js";
  import { formatAxisTick, formatCost, formatTokens } from "./tokens.js";

  /** Rows in the window list; short windows can have ten in the range. */
  const MAX_WINDOWS = 5;

  interface Props {
    accountId: string;
    resource: string;
    label: string;
    /** When the account was last read; a change loads the history again. */
    fetchedAt: string;
    timezone: string;
  }

  let { accountId, resource, label, fetchedAt, timezone }: Props = $props();

  let history = $state.raw<LimitHistoryResponse | null>(null);
  let error: string | null = $state(null);
  let metric: HistoryMetric = $state("percent");
  let selected: number | null = $state(null);
  let plot: HTMLDivElement | undefined = $state();

  $effect(() => {
    void fetchedAt;
    const query = { account_id: accountId, resource, timezone };
    let current = true;
    void (async () => {
      try {
        const readings = await LimitsService.getApiV1LimitsHistory(query);
        if (!current) return;
        error = null;
        // On a reload the amounts already shown stay until new ones arrive.
        if (history?.usage !== "included" || readings.usage !== "available") history = readings;
        if (readings.usage !== "available") return;
        const withUsage = await LimitsService.getApiV1LimitsHistory({ ...query, usage: true });
        if (current) history = withUsage;
      } catch (caught) {
        if (current) error = generatedErrorMessage(caught);
      }
    })();
    return () => (current = false);
  });

  let slots = $derived(history?.slots ?? []);
  let windows = $derived(history?.windows ?? []);
  let weekly = $derived(isWeekly(history?.window_seconds ?? 0));
  let hasUsage = $derived(history?.usage === "included");
  let shown: HistoryMetric = $derived(hasUsage ? metric : "percent");
  let axis = $derived(historyAxis(slots, shown));
  let marks = $derived(resetMarks(slots, windows));
  let labels = $derived(historyXLabels(slots, weekly));
  let lastRead = $derived(slots.findLastIndex((slot) => slot.percent !== undefined));
  let focusIndex = $derived(selected !== null && selected < slots.length ? selected : lastRead);
  let rows = $derived(
    windows
      .map((window, i) => ({ window, label: windowLabel(windows, i, weekly) }))
      .slice(-MAX_WINDOWS)
      .reverse(),
  );

  let options = $derived([
    { value: "percent" as HistoryMetric, label: m.agentsmeter_history_percent() },
    { value: "tokens" as HistoryMetric, label: m.agentsmeter_metric_tokens() },
    { value: "cost" as HistoryMetric, label: m.agentsmeter_metric_cost() },
  ]);

  let note = $derived.by(() => {
    switch (history?.usage) {
      case "included":
        return m.agentsmeter_history_note();
      case "available":
        return error ? null : m.agentsmeter_history_loading();
      case "multiple_accounts":
        return m.agentsmeter_history_multiple_accounts();
      default:
        return m.agentsmeter_history_unsupported();
    }
  });

  function valueText(i: number): string {
    const value = slots[i] && slotValue(slots[i], shown);
    return value === undefined
      ? m.agentsmeter_history_none()
      : formatHistoryValue(value, shown);
  }

  function onkeydown(event: KeyboardEvent, i: number): void {
    let next = i;
    if (event.key === "ArrowRight") next = Math.min(slots.length - 1, i + 1);
    else if (event.key === "ArrowLeft") next = Math.max(0, i - 1);
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = slots.length - 1;
    else return;
    event.preventDefault();
    selected = next;
    plot?.querySelectorAll<HTMLButtonElement>("button.slot")[next]?.focus();
  }
</script>

<div class="history" role="group" aria-label={m.agentsmeter_history_toggle({ limit: label })}>
  {#if error}
    <p class="note" role="alert">{m.agentsmeter_history_load_error({ error })}</p>
  {/if}
  {#if history && windows.length === 0}
    <p class="note">{m.agentsmeter_history_empty()}</p>
  {:else if history}
    <div class="top">
      <div class="readout num" aria-live="polite">
        <span class="value">{valueText(focusIndex)}</span>
        <span class="when">{slots[focusIndex] ? slotLabel(slots[focusIndex]!) : ""}</span>
      </div>
      {#if hasUsage}
        <SegGroup
          label={m.agentsmeter_metric_label()}
          {options}
          value={metric}
          onselect={(value) => (metric = value)}
        />
      {/if}
    </div>

    <div class="chart">
      <div class="y num" aria-hidden="true">
        {#each axis.ticks as tick (tick)}
          <span>{shown === "percent" ? `${tick}%` : formatAxisTick(tick, shown)}</span>
        {/each}
      </div>
      <div
        class="plot"
        bind:this={plot}
        role="group"
        aria-label={m.agentsmeter_history_chart()}
        onmouseleave={() => (selected = null)}
      >
        <div class="grid" aria-hidden="true">
          {#each axis.ticks as tick (tick)}<span></span>{/each}
        </div>
        {#each marks as at, i (i)}
          <span class="reset-mark" aria-hidden="true" style:left={`${at}%`}></span>
        {/each}
        <div class="slots">
          {#each slots as slot, i (slot.start)}
            {@const value = slotValue(slot, shown)}
            <button
              type="button"
              class="slot"
              class:faded={selected !== null && selected !== i}
              tabindex={i === focusIndex ? 0 : -1}
              aria-label={`${slotLabel(slot)}, ${valueText(i)}`}
              onmouseenter={() => (selected = i)}
              onfocus={() => (selected = i)}
              onclick={() => (selected = i)}
              onkeydown={(event) => onkeydown(event, i)}
            >
              {#if value === undefined}
                <span class="gap"></span>
              {:else}
                <span class="fill" style:height={`${(value / axis.top) * 100}%`}></span>
              {/if}
            </button>
          {/each}
        </div>
      </div>
      <span></span>
      <div class="x num" aria-hidden="true">
        {#each labels as text, i (i)}<span>{text}</span>{/each}
      </div>
    </div>

    <table class="num">
      <thead>
        <tr>
          <th scope="col">{m.agentsmeter_history_window()}</th>
          <th scope="col">{m.agentsmeter_history_used()}</th>
          {#if hasUsage}
            <th scope="col">{m.agentsmeter_metric_tokens()}</th>
            <th scope="col">{m.agentsmeter_metric_cost()}</th>
            <th scope="col">{m.agentsmeter_history_per_percent()}</th>
          {/if}
        </tr>
      </thead>
      <tbody>
        {#each rows as row (row.window.read_at)}
          {@const rate = costPerPercent(row.window)}
          <tr class:current={row.window.current}>
            <th scope="row">{row.label}</th>
            <td>{Math.round(row.window.percent)}%</td>
            {#if hasUsage}
              <td>{row.window.usage ? formatTokens(row.window.usage.tokens) : "–"}</td>
              <td>{row.window.usage ? formatCost(row.window.usage.cost) : "–"}</td>
              <td>{rate === undefined ? "–" : formatCost(rate)}</td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
    {#if note}<p class="note">{note}</p>{/if}
  {/if}
</div>

<style>
  .history {
    --plot-h: 104px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-height: 190px;
    margin: 4px 0 10px;
    padding: 12px;
    border-radius: 16px;
    background: var(--am-inset);
  }

  .top {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
    min-height: 38px;
  }

  .readout {
    display: flex;
    flex-direction: column;
  }

  .value {
    font-size: 20px;
    font-weight: 300;
    line-height: 1.2;
  }

  .when {
    font-size: 11px;
    color: var(--am-muted);
  }

  .num {
    font-variant-numeric: tabular-nums;
    letter-spacing: -0.03em;
  }

  .chart {
    display: grid;
    grid-template-columns: 32px minmax(0, 1fr);
    column-gap: 6px;
  }

  .y {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    font-size: 10px;
    line-height: 10px;
    margin: -5px 0;
    height: calc(var(--plot-h) + 10px);
    color: var(--am-muted);
    text-align: right;
  }

  .plot {
    position: relative;
    height: var(--plot-h);
  }

  .grid {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
  }

  .grid span {
    border-top: 1px solid var(--am-hair);
  }

  .reset-mark {
    position: absolute;
    top: -4px;
    bottom: 0;
    border-left: 1px dashed var(--am-muted);
  }

  .slots {
    position: absolute;
    inset: 0;
    display: flex;
  }

  .slot {
    flex: 1;
    min-width: 0;
    height: 100%;
    border: 0;
    padding: 0 0.75px;
    display: block;
    position: relative;
    background: transparent;
    cursor: pointer;
    -webkit-tap-highlight-color: transparent;
  }

  .slot.faded .fill {
    opacity: 0.45;
  }

  .fill,
  .gap {
    position: absolute;
    inset: auto 0.75px 0;
    display: block;
  }

  .fill {
    min-height: 1px;
    border-radius: 2px 2px 0 0;
    background: var(--am-tick-on);
    transition: height 0.26s cubic-bezier(0.22, 1, 0.36, 1);
  }

  /* Nothing was read: hatched, so it cannot pass for 0%. */
  .gap {
    height: 100%;
    background: repeating-linear-gradient(
      135deg,
      var(--am-hair) 0 1px,
      transparent 1px 5px
    );
  }

  .x {
    display: flex;
    justify-content: space-between;
    margin-top: 6px;
    font-size: 10px;
    color: var(--am-muted);
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
  }

  th,
  td {
    padding: 4px 0 4px 6px;
    font-weight: 400;
    text-align: right;
    white-space: nowrap;
  }

  th:first-child {
    padding-left: 0;
    text-align: left;
  }

  thead th {
    font-size: 11px;
    color: var(--am-muted);
  }

  tbody th {
    color: var(--am-muted);
  }

  tbody tr {
    border-top: 1px solid var(--am-hair);
  }

  tr.current th,
  tr.current td {
    font-weight: 500;
    color: var(--am-ink);
  }

  .note {
    margin: 0;
    font-size: 11px;
    line-height: 1.4;
    color: var(--am-muted);
  }

  @media (min-width: 1280px) {
    .history {
      --plot-h: 132px;
      gap: 14px;
      padding: 16px;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .fill {
      transition: none;
    }
  }
</style>
