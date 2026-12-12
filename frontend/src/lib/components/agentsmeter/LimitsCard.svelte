<!--
  One provider's card on the Limits tab: its mark and name, then every
  account with a row per plan limit. Rows draw only what the provider
  reported; a field that is missing is left out, never shown as zero.
-->
<script lang="ts">
  import AgentLogo from "../ui/AgentLogo.svelte";
  import { agentMark } from "../../utils/agent-logos.js";
  import { m } from "../../i18n/index.js";
  import { TICK_COUNT, type MeterRow, type ProviderView } from "./limits.js";

  interface Props {
    provider: ProviderView;
    /** The provider's readings are being refreshed: rows dim and reset times blank. */
    refreshing?: boolean;
    onrefresh?: () => void;
  }

  let { provider, refreshing = false, onrefresh }: Props = $props();

  const ticks = Array.from({ length: TICK_COUNT }, (_, i) => i);
  let hasMark = $derived(agentMark(provider.agent) !== undefined);

  function tickColor(row: MeterRow, stale: boolean): string {
    if (stale || refreshing) return "var(--am-tick-off)";
    if (row.severity === "hot") return "var(--am-hot)";
    if (row.severity === "warn") return "var(--am-warn)";
    return "var(--am-tick-on)";
  }

  function percentColor(row: MeterRow, stale: boolean): string {
    if (stale || refreshing) return "var(--am-muted)";
    if (row.severity === "hot") return "var(--am-hot)";
    if (row.severity === "warn") return "var(--am-warn)";
    return "var(--am-ink)";
  }
</script>

<section class="card" aria-label={m.agentsmeter_limits_section_label({ provider: provider.name })}>
  <div class="head">
    {#if hasMark}
      <AgentLogo
        agent={provider.agent}
        label={provider.kind === "codex" ? provider.name : null}
        size={20}
      />
    {/if}
    <h2>{provider.name}</h2>
    {#if provider.manualRefresh && onrefresh}
      <button
        type="button"
        class="mini"
        aria-label={m.agentsmeter_refresh_provider({ provider: provider.name })}
        onclick={onrefresh}
      >
        <svg
          class:spin={refreshing}
          width="14"
          height="14"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"><path d="M20 11a8 8 0 1 0-2.3 5.7"></path><path d="M20 4v7h-7"></path></svg
        >
      </button>
    {/if}
  </div>

  {#each provider.accounts as account (account.id)}
    <div class="account">
      <div class="account-head">
        <span class="account-name">{account.name}</span>
        <span class="badges">
          {#if account.stale}<span class="badge stale">{m.agentsmeter_stale()}</span>{/if}
          {#if account.plan}<span class="badge">{account.plan}</span>{/if}
        </span>
      </div>
      {#each account.rows as row (row.key)}
        {#if row.kind === "meter"}
          {@const quiet = account.stale || refreshing}
          <div class="row" class:dim={refreshing}>
            <span class="label">{row.label}</span>
            <span class="bar" aria-hidden="true" style:--tick-color={tickColor(row, account.stale)}>
              {#each ticks as tick (tick)}
                <span class="tick" class:on={tick < row.filled}></span>
              {/each}
              {#if row.pace !== undefined && !refreshing}
                <span class="pace" style:left={`calc(${row.pace}% - 1px)`}></span>
              {/if}
            </span>
            <span class="pct num" style:color={percentColor(row, account.stale)}
              >{Math.round(row.percent)}%</span
            >
            <span class="reset num">
              {#if row.reset !== undefined && !refreshing}
                <span class="sr-only">{m.agentsmeter_resets_in()}</span>{row.reset}
              {:else}
                <span aria-hidden="true">–</span>
              {/if}
            </span>
            {#if row.todayDelta !== undefined && !quiet}
              <span class="today num">{m.agentsmeter_today_delta({ delta: Math.round(row.todayDelta) })}</span>
            {/if}
          </div>
        {:else}
          <div class="row kv" class:dim={refreshing}>
            <span class="label">{row.label}</span>
            <span class="amount num">{row.value}</span>
          </div>
        {/if}
      {/each}
    </div>
  {/each}
</section>

<style>
  .card {
    position: relative;
    overflow: hidden;
    border-radius: 28px;
    padding: 16px 18px 8px;
    background: var(--am-surface);
    box-shadow: var(--am-card-shadow);
    backdrop-filter: blur(18px) saturate(140%);
    -webkit-backdrop-filter: blur(18px) saturate(140%);
  }

  .head {
    position: relative;
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 30px;
    margin-bottom: 2px;
  }

  h2 {
    margin: 0;
    font-size: 20px;
    font-weight: 500;
    letter-spacing: -0.02em;
    line-height: 1.2;
  }

  .mini {
    position: relative;
    width: 30px;
    height: 30px;
    border: 0;
    border-radius: 15px;
    padding: 0;
    background: var(--am-inset);
    color: inherit;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    -webkit-tap-highlight-color: transparent;
  }

  /* The visible button is 30px; the touch target is 44px. */
  .mini::after {
    content: "";
    position: absolute;
    inset: -7px;
  }

  .account {
    position: relative;
    padding: 10px 0 8px;
    display: flex;
    flex-direction: column;
    border-top: 1px solid var(--am-hair);
  }

  .head + .account {
    border-top: 0;
  }

  .account-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
    min-height: 30px;
  }

  .account-name {
    font-size: 13px;
    color: var(--am-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .badges {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .badge {
    font-size: 11px;
    font-weight: 600;
    padding: 3px 8px;
    border-radius: 999px;
    background: var(--am-inset);
    color: var(--am-muted);
  }

  .badge.stale {
    font-weight: 500;
    background: transparent;
    box-shadow: inset 0 0 0 1px var(--am-hair);
  }

  .row {
    display: grid;
    grid-template-columns: minmax(96px, auto) minmax(0, 1fr) 46px auto;
    grid-template-rows: auto auto;
    column-gap: 10px;
    align-items: baseline;
    padding: 5px 0;
    transition: opacity 0.2s ease;
  }

  .row.kv {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: 12px;
  }

  .row.dim {
    opacity: 0.45;
  }

  .label {
    font-size: 14px;
    white-space: nowrap;
  }

  .bar {
    position: relative;
    height: 18px;
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
  }

  .tick {
    display: block;
    border-radius: 1px;
    width: 1px;
    height: 10px;
    background: var(--am-tick-off);
  }

  .tick.on {
    width: 2px;
    height: 14px;
    background: var(--tick-color);
  }

  .pace {
    position: absolute;
    bottom: 0;
    height: 18px;
    width: 2px;
    border-radius: 1px;
    background: var(--am-pace);
  }

  .num {
    font-variant-numeric: tabular-nums;
    letter-spacing: -0.03em;
  }

  .pct {
    font-size: 20px;
    font-weight: 300;
    text-align: right;
  }

  .reset {
    font-size: 13px;
    text-align: right;
    color: var(--am-muted);
    white-space: nowrap;
    min-width: 50px;
  }

  .today {
    grid-column: 2;
    grid-row: 2;
    font-size: 11px;
    color: var(--am-muted);
    padding-top: 3px;
  }

  .amount {
    font-size: 20px;
    font-weight: 300;
    text-align: right;
    white-space: nowrap;
  }

  .sr-only {
    position: absolute;
    width: 1px;
    height: 1px;
    margin: -1px;
    padding: 0;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }

  .spin {
    animation: am-spin 0.9s linear infinite;
  }

  @keyframes am-spin {
    to {
      transform: rotate(360deg);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .spin {
      animation: none;
    }

    .row {
      transition: none;
    }
  }

  @media (min-width: 1024px) {
    .card {
      padding: 16px 20px 8px;
    }

    .row {
      grid-template-columns: 104px minmax(0, 1fr) 48px 54px;
      column-gap: 12px;
    }
  }
</style>
