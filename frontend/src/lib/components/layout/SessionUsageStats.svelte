<script lang="ts">
  import { Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import Popover from "../ui/Popover.svelte";
  import { CircleDollarSignIcon, FootprintsIcon, LayersIcon, TriangleAlertIcon } from "../../icons.js";
  import { m } from "../../i18n/index.js";
  import { modelAliases } from "../../stores/modelAliases.svelte.js";
  import { router } from "../../stores/router.svelte.js";
  import { formatCost, formatCount } from "../../utils/format.js";
  import type { SessionUsage, SessionUsageBreakdownEntry } from "./sessionUsage.svelte.js";

  // The usage figures in the session header: the per-step breakdown, token
  // totals, cost, and plan usage. The header owns the group around them,
  // which it shows only when `usage.hasStats` is true.
  interface Props {
    usage: SessionUsage;
  }

  let { usage }: Props = $props();

  function formatBreakdownContext(entry: SessionUsageBreakdownEntry): string {
    const context =
      entry.input_tokens +
      entry.cache_creation_input_tokens +
      entry.cache_read_input_tokens;
    return formatCount(Math.max(0, context));
  }

  function formatBreakdownTitle(entry: SessionUsageBreakdownEntry): string {
    const parts = [
      (entry.model ? modelAliases.name(entry.model) : entry.source),
      `${formatBreakdownContext(entry)} ctx`,
      `${formatCount(Math.max(0, entry.output_tokens))} out`,
    ];
    if (entry.has_cost) {
      parts.push(formatCost(entry.cost));
    }
    return parts.filter(Boolean).join(" · ");
  }
</script>

{#if usage.breakdownCount > 0}
  <span class="usage-breakdown">
    <Popover
      bind:open={usage.breakdownOpen}
      align="end"
      triggerClass="usage-breakdown-trigger"
      triggerTitle={m.session_breadcrumb_usage_breakdown_title()}
      class="usage-breakdown-menu"
      ariaLabel={m.session_breadcrumb_usage_breakdown_title()}
    >
      {#snippet trigger()}
        <FootprintsIcon class="meta-icon" size="12" strokeWidth="2" aria-hidden="true" />
        {m.session_breadcrumb_usage_breakdown_steps({
          count: usage.breakdownCount,
          countLabel: formatCount(usage.breakdownCount),
        })}
      {/snippet}
        {#if usage.breakdownLoading}
          <div class="usage-breakdown-status">
            {m.session_breadcrumb_usage_breakdown_loading()}
          </div>
        {:else if usage.breakdown.length === 0}
          <div class="usage-breakdown-status">
            {m.session_breadcrumb_failed()}
          </div>
        {:else}
        {#each usage.breakdown as row (row.ordinal)}
          <div class="usage-breakdown-row" title={formatBreakdownTitle(row)}>
            <span class="usage-breakdown-label">
              {row.label}
            </span>
            <span class="usage-breakdown-model">
              {row.model ? modelAliases.name(row.model) : row.source}
            </span>
            <span class="usage-breakdown-tokens">
              {formatBreakdownContext(row)} ctx
              <span aria-hidden="true">/</span>
              {formatCount(Math.max(0, row.output_tokens))} out
            </span>
            {#if row.has_cost}
              <span class="usage-breakdown-cost">
                {formatCost(row.cost)}
              </span>
            {/if}
          </div>
        {/each}
        {/if}
    </Popover>
  </span>
{/if}
{#if usage.tokenSummary}
  <span class="token-badge token-badge--desktop">
    <LayersIcon class="meta-icon" size="12" strokeWidth="2" aria-hidden="true" />
    {usage.tokenSummary}
  </span>
  <span
    class="token-badge token-badge--mobile"
    title={usage.tokenSummary}
  >
    {usage.tokenSummary}
  </span>
{/if}
{#if usage.costLabel}
  <span class="cost-badge" title={usage.costTitle}>
    <CircleDollarSignIcon class="meta-icon" size="12" strokeWidth="2" aria-hidden="true" />
    {#if usage.costIsRollup}
      {m.session_breadcrumb_total_cost()}: {usage.costLabel}
    {:else}
      {usage.costLabel}
    {/if}
  </span>
{/if}
{#if usage.planUsageDisplay}
  {@const plan = usage.planUsageDisplay}
  <span class="plan-usage">
    <Popover
      bind:open={usage.planUsageOpen}
      align="end"
      triggerClass={[
        "usage-breakdown-trigger",
        "plan-usage-trigger",
        { "plan-usage-trigger--empty": !plan.hasFigures },
      ]}
      triggerTitle={usage.planUsageTitle}
      class="usage-breakdown-menu plan-usage-menu"
      ariaLabel={m.plan_usage_title()}
    >
      {#snippet trigger()}
        {#if usage.planUsageWarnings.length > 0}
          <TriangleAlertIcon size="10" strokeWidth="2.2" aria-hidden="true" />
        {/if}
        {plan.trigger}
        {#if usage.planUsageSrText}
          <span class="kit-sr-only">, {usage.planUsageSrText}</span>
        {/if}
      {/snippet}
      {@const rootId = plan.countedUnder}
      {@const showFiveHour = plan.groups.some((g) => g.fiveHour)}
        {#if rootId}
          <a
            class="plan-usage-headline plan-usage-root"
            href={router.buildSessionHref(rootId)}
            onclick={(event) => {
              event.preventDefault();
              usage.planUsageOpen = false;
              router.navigateToSession(rootId);
            }}
          >
            {usage.countedUnderLabel}
          </a>
        {:else}
          <div class="plan-usage-headline">{usage.planUsageDisplay.headline}</div>
        {/if}
        {#if usage.planUsageDisplay.staleNote}
          <div class="plan-usage-stale">{usage.planUsageDisplay.staleNote}</div>
        {/if}
        {#if usage.planUsageDisplay.totals.length > 0}
          <ul class="plan-usage-totals">
            {#each usage.planUsageDisplay.totals as line (line)}
              <li>{line}</li>
            {/each}
          </ul>
        {/if}
        {#if usage.planUsageDisplay.groups.length > 0}
          <Table unsorted
            class="plan-usage-groups"
            stickyHeader={false}
            aria-label={m.plan_usage_title()}
          >
            {#snippet header()}
              <TableHeaderCell label={m.plan_usage_col_split()} />
              <TableHeaderCell label={m.plan_usage_col_weekly()} numeric />
              {#if showFiveHour}
                <TableHeaderCell label={m.plan_usage_col_five_hour()} numeric />
              {/if}
              <TableHeaderCell label={m.plan_usage_col_credits()} numeric />
            {/snippet}
            {#each usage.planUsageDisplay.groups as group (group.key)}
              <tr>
                <td>{group.label}</td>
                <td class="plan-usage-num">{group.weekly}</td>
                {#if showFiveHour}
                  <td class="plan-usage-num">{group.fiveHour}</td>
                {/if}
                <td class="plan-usage-num">{group.credits}</td>
              </tr>
            {/each}
          </Table>
        {/if}
        {#if usage.planUsageDisplay.hasFigures}
          <p class="plan-usage-note">{m.plan_usage_credits_note()}</p>
        {/if}
        {#if usage.captureCoverageLines.length > 0}
          <div class="plan-usage-capture">
            {#each usage.captureCoverageLines as line (line)}
              <div>{line}</div>
            {/each}
          </div>
        {/if}
    </Popover>
  </span>
{/if}

<style>
  /* Figures: one 12px muted size on a 16px line, with tabular numerals
     and no fill. The header gives its own figures (date and model) the
     same look, and its gaps alone space them. */
  .token-badge,
  .cost-badge,
  :global(.usage-breakdown-trigger) {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 12px;
    font-weight: 400;
    color: var(--text-muted);
    font-variant-numeric: tabular-nums;
    background: transparent;
    padding: 0;
    line-height: 16px;
    white-space: nowrap;
  }

  .token-badge {
    flex-shrink: 0;
  }

  .token-badge--mobile {
    display: none;
    white-space: nowrap;
  }

  .cost-badge {
    flex-shrink: 0;
  }

  /* Flex wrappers, so the trigger inside sits on the same 16px line as
     the other figures instead of a taller inline line box. */
  .usage-breakdown,
  .plan-usage {
    position: relative;
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
  }

  :global(.plan-usage-trigger) {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  :global(.plan-usage-trigger--empty) {
    font-style: italic;
  }

  :global(.plan-usage-menu) {
    width: min(420px, calc(100vw - 24px));
    max-height: 360px;
    padding: 8px 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .plan-usage-headline {
    font-weight: var(--font-weight-semibold);
    color: var(--text-primary);
  }

  .plan-usage-root {
    color: var(--accent-blue);
    text-decoration: none;
  }

  .plan-usage-root:hover {
    text-decoration: underline;
  }

  .plan-usage-stale {
    color: var(--accent-amber);
  }

  .plan-usage-totals {
    margin: 0;
    padding: 0;
    list-style: none;
    font-variant-numeric: tabular-nums;
  }

  :global(.plan-usage-menu .plan-usage-groups) {
    flex: none;
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-sm);
  }

  .plan-usage-num {
    text-align: right;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .plan-usage-note,
  .plan-usage-capture {
    margin: 0;
    color: var(--text-muted);
    line-height: 1.4;
  }

  .plan-usage-capture {
    padding-top: 6px;
    border-top: 1px solid var(--border-muted);
  }

  /* Usage menus open from plain figures; a dotted underline marks them as
     triggers without adding a chip. */
  /* The block padding grows the hit box to 24px around the 16px line,
     mostly downward to stay clear of the header row above; the negative
     margin keeps the figure's footprint. */
  :global(.usage-breakdown-trigger) {
    list-style: none;
    line-height: 16px;
    padding-block: 2px 6px;
    margin-block: -2px -6px;
    cursor: pointer;
    text-decoration: underline dotted;
    /* Explicit 1px prevents Chromium's auto (font-size / 10 = 1.2px) thickness
       from spilling a fractional anti-aliasing fringe into adjacent rows. */
    text-decoration-thickness: 1px;
    text-decoration-color: color-mix(in srgb, currentColor 45%, transparent);
    text-underline-offset: 3px;
  }

  :global(.usage-breakdown-trigger[data-state="open"]),
  :global(.usage-breakdown-trigger:hover) {
    color: var(--text-secondary);
    text-decoration-color: currentColor;
  }

  :global(.usage-breakdown-menu) {
    width: min(460px, calc(100vw - 24px));
    max-height: 260px;
    padding: 6px;
  }

  .usage-breakdown-status {
    padding: 5px 6px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .usage-breakdown-row {
    display: grid;
    grid-template-columns: minmax(62px, 0.85fr) minmax(90px, 1fr) max-content max-content;
    gap: 8px;
    align-items: center;
    padding: 5px 6px;
    border-radius: var(--radius-sm);
    font-size: 11px;
    line-height: 1.25;
    color: var(--text-secondary);
  }

  .usage-breakdown-row:hover {
    background: var(--ui-hover);
  }

  .usage-breakdown-label,
  .usage-breakdown-model {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .usage-breakdown-label {
    color: var(--text-primary);
    font-weight: 500;
  }

  .usage-breakdown-model {
    color: var(--text-muted);
  }

  .usage-breakdown-tokens,
  .usage-breakdown-cost {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .usage-breakdown-cost {
    color: var(--text-muted);
  }


  @media (min-width: 641px) {
    /* The metadata row's figures share the chips' 16px line, so the
       second row costs 18px instead of 20px. */
    .token-badge,
    .cost-badge,
    :global(.usage-breakdown-trigger) {
      line-height: 16px;
    }
  }

  @media (max-width: 900px) {
    .token-badge--desktop {
      display: none;
    }

    .token-badge--mobile {
      display: inline-flex;
      font-size: 9px;
      padding: 1px 4px;
      max-width: 110px;
      overflow: hidden;
      text-overflow: ellipsis;
    }

    /* Inline only: the block padding keeps the 24px hit box. */
    :global(.usage-breakdown-trigger) {
      font-size: 9px;
      padding-inline: 4px;
    }

    :global(.usage-breakdown-menu) {
      width: min(360px, calc(100vw - 16px));
    }

    .usage-breakdown-row {
      grid-template-columns: minmax(56px, 0.8fr) minmax(68px, 1fr) max-content;
      gap: 6px;
      font-size: 10px;
    }

    .usage-breakdown-cost {
      display: none;
    }

    .usage-breakdown {
      display: none;
    }
  }
</style>
