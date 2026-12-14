<!--
  The Tokens card: period and metric toggles, the headline number, a stacked
  bar chart by model (24 hourly bars for today, daily bars for 7 and 30
  days) and a chip per agent.
-->
<script lang="ts">
  import AgentLogo from "../ui/AgentLogo.svelte";
  import { ChevronLeftIcon, ChevronRightIcon } from "../../icons.js";
  import { agentMark } from "../../utils/agent-logos.js";
  import { agentLabel } from "../../utils/agents.js";
  import { m } from "../../i18n/index.js";
  import type { AgentsMeterStore } from "./agentsmeter.svelte.js";
  import SegGroup from "./SegGroup.svelte";
  import {
    bucketRange,
    bucketSegments,
    dateInZone,
    focusAxisTarget,
    formatAxisTick,
    formatFocusDay,
    formatMetric,
    groupAgents,
    groupModels,
    hourlyXLabels,
    lastActiveBucket,
    metricValue,
    niceAxis,
    splitBigNumber,
    splitChipRows,
    tooltipOrigin,
    weekdayLabel,
    type Metric,
    type Period,
  } from "./tokens.js";

  interface Props {
    store: AgentsMeterStore;
    desktop?: boolean;
  }

  let { store, desktop = false }: Props = $props();

  let series = $derived(store.series);
  let metric = $derived(store.metric);
  let other: Metric = $derived(metric === "tokens" ? "cost" : "tokens");
  let buckets = $derived(series?.buckets ?? []);
  let kind = $derived(series?.bucket ?? "hour");
  let grouping = $derived(groupModels(series?.models ?? [], metric));
  let emptyStep = $derived(metric === "tokens" ? 1_000_000 : 1);
  let totals = $derived(buckets.map((bucket) => metricValue(bucket, metric)));
  let dayMax = $derived(Math.max(0, ...totals));
  let baseValue = $derived(
    store.focusDay ? (metric === "cost" ? store.focusBaseValue.cost : store.focusBaseValue.tokens) : 0,
  );
  let baseTop = $derived(baseValue > 0 ? niceAxis(baseValue, emptyStep).top : 0);
  let axisTarget = $derived(store.focusDay ? focusAxisTarget(dayMax, baseTop, 0.2) : dayMax);
  let axis = $derived(niceAxis(axisTarget, emptyStep));
  let bars = $derived(
    buckets.map((bucket, i) => ({
      total: totals[i]!,
      segments: bucketSegments(bucket, grouping, metric),
      range: bucketRange(bucket.start, buckets[i + 1]?.start, kind),
    })),
  );

  // A new series clears the selection; hovering, focusing or clicking a bar selects it.
  let selected: number | null = $state(null);
  let pointer: { x: number; y: number } | null = $state(null);
  let plotW = $state(0);
  let plotH = $state(0);
  let tipW = $state(168);
  let tipH = $state(80);
  $effect(() => {
    void series;
    selected = null;
    pointer = null;
  });

  let focusIndex = $derived(selected ?? Math.max(0, lastActiveBucket(buckets, metric)));

  function pick(i: number, fromPointer = false): void {
    selected = totals[i]! > 0 ? i : null;
    if (!fromPointer) pointer = null;
  }

  function onBarClick(i: number): void {
    if (kind === "day" && !store.focusDay && buckets[i]) {
      selected = null;
      pointer = null;
      void store.selectDay(buckets[i]!.start.slice(0, 10));
      return;
    }
    pick(i);
  }

  let plot: HTMLDivElement | undefined = $state();

  function onkeydown(event: KeyboardEvent, i: number): void {
    let next = i;
    if (event.key === "ArrowRight") next = Math.min(buckets.length - 1, i + 1);
    else if (event.key === "ArrowLeft") next = Math.max(0, i - 1);
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = buckets.length - 1;
    else if (event.key === "Escape") {
      selected = null;
      return;
    } else return;
    event.preventDefault();
    pick(next);
    plot?.querySelectorAll<HTMLButtonElement>("button.bar")[next]?.focus();
  }

  let tooltip = $derived.by(() => {
    if (selected === null || !bars[selected]) return null;
    const bar = bars[selected]!;
    const anchor = pointer ?? {
      x: ((selected + 0.5) / Math.max(1, buckets.length)) * plotW,
      y: 8,
    };
    const pos =
      plotW > 0 && plotH > 0
        ? tooltipOrigin(
            anchor,
            { width: tipW || 168, height: tipH || 80 },
            { width: plotW, height: plotH },
          )
        : { x: 8, y: 8 };
    return {
      range: bar.range,
      total: formatMetric(bar.total, metric),
      rows: grouping.groups
        .map((group, i) => ({
          index: i,
          name: group.name,
          color: group.color,
          value: bar.segments[i]!,
        }))
        .filter((row) => row.value > 0),
      x: pos.x,
      y: pos.y,
    };
  });

  let big = $derived(series ? splitBigNumber(metricValue(series.total, metric), metric) : null);
  let small = $derived(series ? formatMetric(metricValue(series.total, other), other) : null);

  let agents = $derived(groupAgents(series?.agents ?? [], metric));
  let agentRows = $derived(splitChipRows(agents));

  let periodOptions = $derived([
    { value: "24h" as Period, label: desktop ? m.agentsmeter_period_24h_long() : m.agentsmeter_period_24h() },
    { value: "7d" as Period, label: desktop ? m.agentsmeter_period_7d_long() : m.agentsmeter_period_7d() },
    { value: "30d" as Period, label: desktop ? m.agentsmeter_period_30d_long() : m.agentsmeter_period_30d() },
  ]);
  let metricOptions = $derived([
    { value: "tokens" as Metric, label: m.agentsmeter_metric_tokens() },
    { value: "cost" as Metric, label: m.agentsmeter_metric_cost() },
  ]);

  let today = $derived(dateInZone(new Date(), store.timezone));
  let focusDayLabel = $derived(
    store.focusDay
      ? formatFocusDay(store.focusDay, today, {
          today: m.agentsmeter_day_today(),
          yesterday: m.agentsmeter_day_yesterday(),
        })
      : "",
  );

  // X-axis labels: clock hours for hourly, weekdays under 7 bars, five dates for 30.
  let xLabels = $derived.by(() => {
    if (kind === "hour") return hourlyXLabels(buckets, store.period === "24h" && !store.focusDay);
    if (buckets.length <= 7) return buckets.map((bucket) => weekdayLabel(bucket.start));
    const last = buckets.length - 1;
    return [0, 1, 2, 3, 4].map((i) =>
      bucketRange(buckets[Math.round((i * last) / 4)]!.start, undefined, "day"),
    );
  });
  let xAligned = $derived(kind === "day" && buckets.length <= 7);

  let gap = $derived(kind === "hour" ? (desktop ? 3 : 1.5) : buckets.length <= 7 ? 6 : 1.5);
</script>

<section class="card" aria-label={m.agentsmeter_tab_tokens()}>
  <div class="wash" aria-hidden="true"></div>

  <div class="toggles">
    <SegGroup
      label={m.agentsmeter_period_label()}
      options={periodOptions}
      value={store.period}
      onselect={(value) => void store.setPeriod(value)}
    />
    <SegGroup
      label={m.agentsmeter_metric_label()}
      options={metricOptions}
      value={metric}
      onselect={(value) => store.setMetric(value)}
    />
  </div>

  {#if store.seriesError}
    <div class="notice" role="alert">
      <span>{m.agentsmeter_series_load_error({ error: store.seriesError })}</span>
      <button type="button" onclick={() => void store.loadSeries()}>{m.agentsmeter_retry()}</button>
    </div>
  {/if}

  {#if store.focusDay}
    <div class="day-nav">
      <button
        type="button"
        class="day-back"
        aria-label={m.agentsmeter_back_to_days()}
        onclick={() => void store.selectDay(null)}
      >
        <ChevronLeftIcon size={14} strokeWidth={2} aria-hidden="true" />
        <span>{m.agentsmeter_back()}</span>
      </button>
      <div class="day-pager">
        <button
          type="button"
          class="day-step"
          aria-label={m.agentsmeter_previous_day()}
          onclick={() => void store.stepDay(-1)}
        >
          <ChevronLeftIcon size={15} strokeWidth={2} aria-hidden="true" />
        </button>
        <span class="day-title">{focusDayLabel}</span>
        <button
          type="button"
          class="day-step"
          aria-label={m.agentsmeter_next_day()}
          disabled={store.focusDay >= today}
          onclick={() => void store.stepDay(1)}
        >
          <ChevronRightIcon size={15} strokeWidth={2} aria-hidden="true" />
        </button>
      </div>
      <span aria-hidden="true"></span>
    </div>
  {/if}

  <div class="headline">
    <div class="big-col">
      <span class="big num">
        {#if big}{big.value}<span class="unit">{big.unit}</span>{:else}–{/if}
      </span>
      <span class="caption"
        >{metric === "tokens" ? m.agentsmeter_caption_tokens() : m.agentsmeter_caption_cost()}</span
      >
    </div>
    <div class="small-col">
      <span class="small num">{small ?? "–"}</span>
      <span class="caption"
        >{other === "tokens" ? m.agentsmeter_caption_tokens() : m.agentsmeter_caption_cost()}</span
      >
    </div>
  </div>

  <div class="chart" style:--gap={`${gap}px`}>
    {#key axis.top}
      <div class="y num" class:shifted={Boolean(store.focusDay)} aria-hidden="true">
        {#each axis.ticks as tick (tick)}<span>{formatAxisTick(tick, metric)}</span>{/each}
      </div>
    {/key}
    <div
      class="plot"
      bind:this={plot}
      bind:clientWidth={plotW}
      bind:clientHeight={plotH}
      role="group"
      aria-label={kind === "hour" ? m.agentsmeter_chart_hourly() : m.agentsmeter_chart_daily()}
      onpointermove={(event) => {
        if (event.pointerType === "touch") return;
        const rect = event.currentTarget.getBoundingClientRect();
        pointer = { x: event.clientX - rect.left, y: event.clientY - rect.top };
      }}
      onmouseleave={() => {
        selected = null;
        pointer = null;
      }}
      onfocusout={(event) => {
        const next = event.relatedTarget;
        if (!(next instanceof Node) || !event.currentTarget.contains(next)) {
          selected = null;
          pointer = null;
        }
      }}
    >
      <div class="grid" aria-hidden="true">
        {#each axis.ticks as tick, i (tick)}
          <span class={i === axis.ticks.length - 1 ? "base" : "dash"}></span>
        {/each}
      </div>
      {#key `${store.seriesPeriod}:${store.seriesIsFocus}`}
        <div
          class="bars"
          style:grid-template-columns={`repeat(${Math.max(1, buckets.length)}, minmax(0, 1fr))`}
        >
          {#each bars as bar, i (i)}
            <button
              type="button"
              class="bar"
              class:faded={selected !== null && selected !== i && bar.total > 0}
              tabindex={i === focusIndex ? 0 : -1}
              aria-label={bar.total > 0
                ? m.agentsmeter_bar_aria({ range: bar.range, total: formatMetric(bar.total, metric) })
                : m.agentsmeter_bar_none({ range: bar.range })}
              onmouseenter={() => pick(i, true)}
              onfocus={() => pick(i)}
              onclick={() => onBarClick(i)}
              onkeydown={(event) => onkeydown(event, i)}
            >
              <span class="bar-stack" aria-hidden="true">
                {#each bar.segments as value, g (g)}
                  {#if value > 0}
                    <span
                      class="seg-fill"
                      style:height={`${(value / axis.top) * 100}%`}
                      style:background={grouping.groups[g]?.color}
                    ></span>
                  {/if}
                {/each}
              </span>
            </button>
          {/each}
        </div>
      {/key}
      {#if series && series.total.tokens === 0 && series.total.cost === 0}
        <p class="empty">{m.agentsmeter_no_usage()}</p>
      {/if}
      {#if tooltip}
        <div
          class="tip"
          role="status"
          bind:offsetWidth={tipW}
          bind:offsetHeight={tipH}
          style:left={`${tooltip.x}px`}
          style:top={`${tooltip.y}px`}
        >
          <div class="tip-head num"><span>{tooltip.range}</span><span>{tooltip.total}</span></div>
          {#each tooltip.rows as row (row.index)}
            <div class="tip-row num">
              <span
                class="swatch"
                style:background={row.color}
              ></span>
              <span class="tip-name">{row.name}</span>
              <span>{formatMetric(row.value, metric)}</span>
            </div>
          {/each}
        </div>
      {/if}
    </div>
    <span></span>
    <div class="x num" class:aligned={xAligned} aria-hidden="true" style:--n={xLabels.length}>
      {#each xLabels as label, i (i)}<span>{label}</span>{/each}
    </div>
  </div>

  {#if agentRows.length > 0}
    <div class="chips">
      {#each agentRows as row, r (r)}
        <div class="chip-row">
          {#each row as agent (agent.agent)}
            <div class="chip">
              <span class="chip-name">
                {#if agentMark(agent.agent)}<AgentLogo agent={agent.agent} size={12} />{/if}
                {agentLabel(agent.agent)}
              </span>
              <span class="chip-main num">{formatMetric(metricValue(agent, metric), metric)}</span>
              <span class="chip-sub num">{formatMetric(metricValue(agent, other), other)}</span>
            </div>
          {/each}
        </div>
      {/each}
    </div>
  {/if}
</section>

<style>
  .card {
    position: relative;
    overflow: hidden;
    border-radius: 28px;
    padding: 18px 20px;
    background: var(--am-surface);
    box-shadow: var(--am-card-shadow);
    backdrop-filter: blur(18px) saturate(140%);
    -webkit-backdrop-filter: blur(18px) saturate(140%);
    display: flex;
    flex-direction: column;
    gap: 16px;
    --plot-h: 196px;
    --tip-w: 168px;
  }

  .wash {
    position: absolute;
    inset: 0;
    pointer-events: none;
    background: var(--am-wash);
  }

  .toggles {
    position: relative;
    display: flex;
    justify-content: space-between;
    gap: 8px;
  }

  .notice {
    position: relative;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 12px;
    border-radius: 14px;
    font-size: 13px;
    color: var(--am-hot);
    background: var(--am-inset);
  }

  .notice button {
    flex: none;
    min-height: 44px;
    padding: 0 8px;
    border: 0;
    background: transparent;
    font: inherit;
    font-weight: 600;
    color: var(--am-ink);
    cursor: pointer;
  }

  .day-nav {
    position: relative;
    display: grid;
    grid-template-columns: 1fr auto 1fr;
    align-items: center;
    gap: 8px;
  }

  .day-back,
  .day-step {
    border: 0;
    background: transparent;
    color: var(--am-muted);
    font: inherit;
    cursor: pointer;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    -webkit-tap-highlight-color: transparent;
  }

  .day-back {
    justify-self: start;
    gap: 2px;
    min-height: 28px;
    padding: 0 10px 0 6px;
    font-size: 12px;
    font-weight: 500;
    line-height: 1;
  }

  .day-pager {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .day-step {
    width: 28px;
    height: 28px;
    padding: 0;
  }

  .day-step:disabled {
    opacity: 0.3;
    cursor: default;
  }

  .day-back:hover,
  .day-step:not(:disabled):hover {
    color: var(--am-ink);
    background: var(--am-inset);
  }

  .day-title {
    width: 116px;
    font-size: 13px;
    font-weight: 600;
    line-height: 1;
    font-variant-numeric: tabular-nums;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    text-align: center;
  }

  .headline {
    position: relative;
    display: flex;
    justify-content: space-between;
    align-items: flex-end;
  }

  .big-col,
  .small-col {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .small-col {
    align-items: flex-end;
  }

  .num {
    font-variant-numeric: tabular-nums;
    letter-spacing: -0.03em;
  }

  .big {
    font-size: 68px;
    font-weight: 200;
    line-height: 0.9;
  }

  .unit {
    font-size: 30px;
    font-weight: 300;
    margin-left: 2px;
  }

  .small {
    font-size: 22px;
    font-weight: 300;
    line-height: 1;
  }

  .caption {
    font-size: 13px;
    color: var(--am-muted);
  }

  .chart {
    position: relative;
    display: grid;
    grid-template-columns: 30px minmax(0, 1fr);
    column-gap: 6px;
  }

  .y {
    height: var(--plot-h);
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    font-size: 10px;
    color: var(--am-muted);
    text-align: right;
    transform: translateY(-5px);
  }

  .y.shifted {
    animation: am-y-shift 0.22s cubic-bezier(0.22, 1, 0.36, 1);
  }

  @keyframes am-y-shift {
    from {
      opacity: 0.3;
      transform: translateY(-2px);
    }
    to {
      opacity: 1;
      transform: translateY(-5px);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .y.shifted {
      animation: none;
    }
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

  .dash {
    border-top: 1px dashed var(--am-hair);
  }

  .base {
    border-top: 1px solid var(--am-hair);
  }

  .bars {
    position: absolute;
    inset: 0;
    display: grid;
    align-items: end;
  }

  .bar {
    height: var(--plot-h);
    border: 0;
    padding: 0 var(--gap, 1.5px);
    background: transparent;
    cursor: pointer;
    min-width: 0;
    transition: opacity 0.15s ease;
    -webkit-tap-highlight-color: transparent;
  }

  /* Safari can collapse the width of flex children placed directly in a button. */
  .bar-stack {
    display: flex;
    flex-direction: column-reverse;
    width: 100%;
    height: 100%;
  }

  .bar.faded {
    opacity: 0.4;
  }

  .seg-fill {
    display: block;
    flex: none;
    box-sizing: border-box;
    min-height: 1px;
    border-radius: 2px;
    transition: height 0.26s cubic-bezier(0.22, 1, 0.36, 1);
  }

  /*
   * The 1px gap between segments comes out of the upper segment's own
   * height, so a stack never rises above its value on the axis.
   */
  .seg-fill + .seg-fill {
    min-height: 2px;
    border-bottom: 1px solid transparent;
    background-clip: padding-box;
  }

  @media (prefers-reduced-motion: reduce) {
    .seg-fill {
      transition: none;
    }
  }

  .empty {
    position: absolute;
    inset: 0;
    margin: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 13px;
    color: var(--am-muted);
    pointer-events: none;
  }

  .tip {
    position: absolute;
    min-width: 144px;
    max-width: min(220px, calc(100% - 16px));
    box-sizing: border-box;
    border-radius: 14px;
    padding: 10px 12px;
    background: var(--am-tip-bg);
    color: var(--am-tip-ink);
    border: 1px solid var(--am-tip-border);
    backdrop-filter: blur(12px);
    -webkit-backdrop-filter: blur(12px);
    box-shadow: 0 12px 24px -12px rgba(0, 0, 0, 0.5);
    display: flex;
    flex-direction: column;
    gap: 5px;
    pointer-events: none;
    z-index: 2;
  }

  .tip-head {
    display: flex;
    justify-content: space-between;
    font-size: 12px;
    font-weight: 600;
  }

  .tip-row {
    display: grid;
    grid-template-columns: 8px minmax(0, 1fr) auto;
    column-gap: 6px;
    align-items: center;
    font-size: 11px;
  }

  .swatch {
    width: 8px;
    height: 8px;
    border-radius: 2px;
  }

  .tip-name {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .x {
    display: flex;
    justify-content: space-between;
    margin-top: 8px;
    font-size: 10px;
    color: var(--am-muted);
  }

  .x.aligned span {
    flex: 1;
    text-align: center;
  }

  .chips {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .chip-row {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .chip {
    flex: 1 1 96px;
    min-width: 0;
    border-radius: 14px;
    padding: 8px 10px;
    background: var(--am-inset);
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .chip-name {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--am-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .chip-main {
    font-size: 17px;
    font-weight: 400;
  }

  .chip-sub {
    font-size: 11px;
    color: var(--am-muted);
  }

  @media (prefers-reduced-motion: reduce) {
    .bar {
      transition: none;
    }
  }

  @media (min-width: 1280px) {
    .card {
      padding: 20px 24px;
      gap: 18px;
      --plot-h: 240px;
      --tip-w: 184px;
    }

    .big {
      font-size: 80px;
      line-height: 0.88;
    }

    .unit {
      font-size: 36px;
      margin-left: 3px;
    }

    .small {
      font-size: 24px;
    }

    .chart {
      grid-template-columns: 34px minmax(0, 1fr);
      column-gap: 8px;
    }

    .y {
      font-size: 11px;
      transform: translateY(-6px);
    }

    .x {
      font-size: 11px;
    }

    .chips,
    .chip-row {
      gap: 10px;
    }

    .chip {
      padding: 8px 12px;
    }

    .chip-main {
      font-size: 18px;
    }
  }
</style>
