<script lang="ts">
  import { tick } from "svelte";
  import SegmentedControl from "../ui/SegmentedControl.svelte";
  import { formatCount } from "../../utils/format.js";
  import { Chart, Layer, Rect, Text } from "layerchart";
  import { analytics } from "../../stores/analytics.svelte.js";
  import { overlayScrollbars, Table } from "@kenn-io/kit-ui";
  import PanelStatus from "./PanelStatus.svelte";
  import type { HeatmapMetric } from "../../stores/analytics.svelte.js";
  import { formatDateTime, getLocale, m } from "../../i18n/index.js";
  import { heatmapLevelColor } from "./heatmapRamp.js";

  const MAX_CELL_SIZE = 16;
  const MAX_CELL_GAP = 2;
  const MAX_CELL_STEP = MAX_CELL_SIZE + MAX_CELL_GAP;
  const MIN_CELL_STEP = 10;
  const MAX_FIT_COLS = 53;
  const LABEL_WIDTH = 36;
  const HEADER_HEIGHT = 16;
  const DAY_LABELS = ["", "Mon", "", "Wed", "", "Fri", ""];

  interface DayCell {
    date: string;
    value: number;
    level: number;
    dayOfWeek: number;
  }

  function metricLabel(metric: HeatmapMetric): string {
    switch (metric) {
      case "sessions":
        return m.analytics_metric_sessions();
      case "output_tokens":
        return m.analytics_metric_output_tokens();
      default:
        return m.analytics_metric_messages();
    }
  }

  let tooltip = $state<{
    x: number;
    y: number;
    text: string;
  } | null>(null);
  let containerWidth = $state(0);
  let scrollEl = $state<HTMLDivElement | null>(null);

  function dayLabel(date: string): string {
    return formatDateTime(`${date}T00:00:00`, {
      month: "short",
      day: "numeric",
      year: "numeric",
    });
  }

  function handleCellHover(
    e: MouseEvent,
    cell: DayCell,
  ) {
    const rect = (
      e.currentTarget as SVGElement
    ).getBoundingClientRect();
    tooltip = {
      x: rect.left + rect.width / 2,
      y: rect.top - 4,
      text: `${dayLabel(cell.date)}: ${formatCount(cell.value)} ${metricLabel(analytics.metric)}`,
    };
  }

  function handleCellLeave() {
    tooltip = null;
  }

  function handleCellClick(cell: DayCell) {
    analytics.selectDate(cell.date);
  }

  // Use a simple pre-computed grid
  const grid = $derived.by(() => {
    const entries = analytics.heatmap?.entries;
    if (!entries || entries.length === 0) {
      return { cols: [] as DayCell[][], months: [] as { col: number; label: string }[] };
    }

    const cols: DayCell[][] = [];
    let currentCol: DayCell[] = [];
    let lastMonth = "";
    const monthLabels: { col: number; label: string }[] = [];
    const spansMultipleYears =
      entries[0]!.date.slice(0, 4) !==
      entries[entries.length - 1]!.date.slice(0, 4);

    for (let i = 0; i < entries.length; i++) {
      const entry = entries[i]!;
      const d = new Date(entry.date + "T00:00:00");
      const dow = d.getDay();
      const cell: DayCell = {
        date: entry.date,
        value: entry.value,
        level: entry.level,
        dayOfWeek: dow,
      };

      // New column on Sunday (except first entry)
      if (i > 0 && dow === 0) {
        cols.push(currentCol);
        currentCol = [];
      }

      const monthKey = entry.date.slice(0, 7);
      if (monthKey !== lastMonth && dow <= 3) {
        const label =
          spansMultipleYears && d.getMonth() === 0
            ? String(d.getFullYear())
            : d.toLocaleString(getLocale(), { month: "short" });
        monthLabels.push({ col: cols.length, label });
        lastMonth = monthKey;
      }

      currentCol.push(cell);
    }
    if (currentCol.length > 0) {
      cols.push(currentCol);
    }

    return { cols, months: monthLabels };
  });

  const activeDays = $derived(grid.cols.flat().filter((cell) => cell.value > 0));

  const cellStep = $derived.by(() => {
    if (grid.cols.length === 0 || containerWidth === 0) {
      return MAX_CELL_STEP;
    }
    const visibleCols = Math.min(grid.cols.length, MAX_FIT_COLS);
    return Math.min(
      MAX_CELL_STEP,
      Math.max(
        MIN_CELL_STEP,
        (containerWidth - LABEL_WIDTH - 4) / visibleCols,
      ),
    );
  });
  const cellGap = $derived(Math.min(MAX_CELL_GAP, cellStep * 0.2));
  const cellSize = $derived(Math.max(1, cellStep - cellGap));
  const svgWidth = $derived(
    grid.cols.length * cellStep + 4,
  );
  const svgHeight = $derived(
    7 * cellStep + HEADER_HEIGHT + 4,
  );

  const rangeKey = $derived.by(() => {
    const entries = analytics.heatmap?.entries;
    if (!entries || entries.length === 0) return "";
    return `${entries[0]!.date}:${entries[entries.length - 1]!.date}`;
  });

  let lastScrolledRangeKey = "";

  $effect(() => {
    const el = scrollEl;
    const key = rangeKey;
    const width = svgWidth;
    const viewport = containerWidth;
    if (!key) {
      lastScrolledRangeKey = "";
      return;
    }
    if (!el || width === 0) return;
    if (key === lastScrolledRangeKey && viewport > 0) return;
    let cancelled = false;
    void tick().then(() => {
      if (cancelled || el !== scrollEl) return;
      el.scrollLeft = Math.max(0, el.scrollWidth - el.clientWidth);
    });
    if (viewport > 0) {
      lastScrolledRangeKey = key;
    }
    return () => {
      cancelled = true;
    };
  });

  const metricOptions = $derived([
    { value: "messages", label: m.analytics_metric_messages() },
    { value: "sessions", label: m.analytics_metric_sessions() },
    { value: "output_tokens", label: m.analytics_metric_output_tokens() },
  ]);
</script>

<div class="heatmap-container">
  <div class="heatmap-header">
    <h3 class="chart-title">{m.analytics_activity_title()}</h3>
    <SegmentedControl
      class="metric-toggle"
      options={metricOptions}
      value={analytics.metric}
      onchange={(next) => analytics.setMetric(next as HeatmapMetric)}
    />
  </div>

  <PanelStatus
    hasData={analytics.heatmap !== null}
    pending={analytics.querying.heatmap}
    error={analytics.errors.heatmap}
    onRetry={() => analytics.fetchHeatmap()}
  />
  {#if grid.cols.length > 0}
    <!-- Clicking a day is a pointer shortcut; the date range picker can
         filter to the same day from the keyboard. Screen readers read the
         active days from the table below instead of a year of unlabelled
         squares. -->
    <div class="heatmap-body" bind:clientWidth={containerWidth} aria-hidden="true">
      <svg
        class="day-labels-svg"
        width={LABEL_WIDTH}
        height={svgHeight}
        aria-hidden="true"
      >
        {#each DAY_LABELS as label, i}
          {#if label}
            <text
              x={LABEL_WIDTH - 4}
              y={i * cellStep + HEADER_HEIGHT + cellSize - 1}
              class="day-label"
              text-anchor="end"
            >
              {label}
            </text>
          {/if}
        {/each}
      </svg>
      <div
        class="heatmap-scroll"
        bind:this={scrollEl}
        onscroll={handleCellLeave}
        {@attach overlayScrollbars({ axis: "x" })}
      >
        <Chart
          width={svgWidth}
          height={svgHeight}
          padding={0}
        >
          <Layer class="heatmap-svg">
            {#each grid.months as month}
              <Text
                value={month.label}
                x={month.col * cellStep}
                y={HEADER_HEIGHT - 4}
                class="month-label"
              />
            {/each}

            {#each grid.cols as col, colIdx}
              {#each col as cell}
                <Rect
                  x={colIdx * cellStep}
                  y={cell.dayOfWeek * cellStep + HEADER_HEIGHT}
                  width={cellSize}
                  height={cellSize}
                  rx={2}
                  fill={heatmapLevelColor(cell.level)}
                  class={`heatmap-cell${cell.value > 0 || analytics.selectedDate === cell.date ? " clickable" : ""}${analytics.selectedDate === cell.date ? " selected" : ""}`}
                  onmouseenter={(event) => handleCellHover(event, cell)}
                  onmouseleave={handleCellLeave}
                  onclick={() => {
                    if (cell.value > 0 || analytics.selectedDate === cell.date)
                      handleCellClick(cell);
                  }}
                />
              {/each}
            {/each}
          </Layer>
        </Chart>
      </div>
    </div>

    <!-- A screen-reader copy of the chart data: never shown, so nothing to sort. -->
    <Table bare unsorted class="kit-sr-only">
      <caption>{m.analytics_activity_title()}</caption>
      <thead>
        <tr>
          <th scope="col">{m.analytics_skill_trend_date()}</th>
          <th scope="col">{metricLabel(analytics.metric)}</th>
        </tr>
      </thead>
      <tbody>
        {#each activeDays as cell (cell.date)}
          <tr>
            <th scope="row">{dayLabel(cell.date)}</th>
            <td>{formatCount(cell.value)}</td>
          </tr>
        {/each}
      </tbody>
    </Table>

    {#if tooltip}
      <div
        class="tooltip"
        style="left: {tooltip.x}px; top: {tooltip.y}px;"
      >
        <span>{tooltip.text}</span>
      </div>
    {/if}
  {:else if analytics.heatmap}
    <div class="empty">{m.shared_no_data_for_period()}</div>
  {/if}
</div>

<style>
  .heatmap-container {
    position: relative;
    flex: 1;
  }

  .heatmap-header {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    margin-bottom: 8px;
  }

  .chart-title {
    font-size: 12px;
    font-weight: var(--font-weight-semibold);
    color: var(--text-primary);
  }

  .heatmap-body {
    display: flex;
    align-items: flex-start;
    justify-content: center;
    min-width: 0;
  }

  .day-labels-svg {
    flex-shrink: 0;
    display: block;
  }

  .heatmap-scroll {
    flex: 0 1 auto;
    overflow-x: auto;
    overflow-y: hidden;
    padding-bottom: 8px;
    min-width: 0;
  }

  .heatmap-container :global(.heatmap-svg) {
    display: block;
  }

  .heatmap-container :global(.day-label),
  .heatmap-container :global(.month-label) {
    font-size: 11px;
    fill: var(--text-secondary);
    font-family: var(--font-sans);
  }

  .heatmap-container :global(.heatmap-cell) {
    cursor: default;
  }

  .heatmap-container :global(.heatmap-cell.clickable) {
    cursor: pointer;
  }

  .heatmap-container :global(.heatmap-cell.clickable:hover) {
    opacity: 0.8;
    stroke: var(--text-muted);
    stroke-width: 1;
  }

  .heatmap-container :global(.heatmap-cell.selected) {
    stroke: var(--text-primary);
    stroke-width: 2;
  }

  .tooltip {
    position: fixed;
    transform: translateX(-50%) translateY(-100%);
    padding: 4px 8px;
    background: var(--text-primary);
    color: var(--bg-primary);
    font-size: 11px;
    border-radius: var(--radius-sm);
    white-space: nowrap;
    pointer-events: none;
    z-index: var(--z-tooltip);
  }

  .empty {
    color: var(--text-muted);
    font-size: 12px;
    padding: 24px;
    text-align: center;
  }
</style>
