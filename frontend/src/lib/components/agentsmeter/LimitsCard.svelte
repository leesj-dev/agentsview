<!--
  One provider's card on the Limits tab: its mark and name, then every
  account with a row per plan limit. Rows draw only what the provider
  reported; a field that is missing is left out, never shown as zero.
-->
<script lang="ts">
  import AgentLogo from "../ui/AgentLogo.svelte";
  import { agentMark } from "../../utils/agent-logos.js";
  import { m } from "../../i18n/index.js";
  import { ChevronRightIcon, LaptopIcon, RefreshCwIcon } from "../../icons.js";
  import LimitHistory from "./LimitHistory.svelte";
  import { TICK_COUNT, signInAgent, type MeterRow, type ProviderView } from "./limits.js";

  interface Props {
    provider: ProviderView;
    /**
     * New readings are being fetched. The stored readings stay on the card;
     * the header only says that an update is running.
     */
    refreshing?: boolean;
    /** The account a switch is signing its coding agent in to. */
    switchingAccount?: string | null;
    /** The last switch's failure, shown under its account. */
    switchError?: { accountId: string; message: string } | null;
    /** Signs the account's coding agent in to it; no Switch buttons without it. */
    onSwitch?: (accountId: string) => void;
    /** IANA timezone the history's slots align to. */
    timezone?: string;
  }

  let {
    provider,
    refreshing = false,
    switchingAccount = null,
    switchError = null,
    onSwitch,
    timezone = "UTC",
  }: Props = $props();

  let agent = $derived(signInAgent(provider.kind));

  // One history is open per card, so the card stays short on a phone.
  let openHistory: string | null = $state(null);

  const ticks = Array.from({ length: TICK_COUNT }, (_, i) => i);
  let hasMark = $derived(agentMark(provider.agent) !== undefined);

  function tickColor(row: MeterRow, stale: boolean): string {
    if (stale) return "var(--am-tick-off)";
    if (row.severity === "hot") return "var(--am-hot)";
    if (row.severity === "warn") return "var(--am-warn)";
    return "var(--am-tick-on)";
  }

  function percentColor(row: MeterRow, stale: boolean): string {
    if (stale) return "var(--am-muted)";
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
    {#if refreshing}
      <span class="updating">
        <span class="spin" aria-hidden="true"><RefreshCwIcon size={12} strokeWidth={2} /></span>
        {m.agentsmeter_updating()}
      </span>
    {/if}
  </div>

  {#each provider.accounts as account (account.id)}
    <div class="account">
      <div class="account-head">
        <span class="account-label">
          {#if account.signIn?.active}
            <span
              class="here"
              role="img"
              aria-label={m.agentsmeter_signed_in_here({ agent })}
              title={m.agentsmeter_signed_in_here({ agent })}
            >
              <LaptopIcon size={14} strokeWidth={2} />
            </span>
          {/if}
          <span class="account-name">{account.name}</span>
          {#if account.signIn?.switchable && onSwitch}
            <button
              type="button"
              class="switch"
              disabled={switchingAccount !== null}
              aria-busy={switchingAccount === account.id}
              aria-label={m.agentsmeter_switch_label({ agent, account: account.name })}
              onclick={() => onSwitch(account.id)}
            >
              {switchingAccount === account.id ? m.agentsmeter_switching() : m.agentsmeter_switch()}
            </button>
          {/if}
        </span>
        <span class="badges">
          {#if account.stale}<span class="badge stale">{m.agentsmeter_stale()}</span>{/if}
          {#if account.plan}<span class="badge">{account.plan}</span>{/if}
        </span>
      </div>
      {#if switchError?.accountId === account.id}
        <p class="switch-error" role="alert">{m.agentsmeter_switch_error({ error: switchError.message })}</p>
      {/if}
      {#each account.rows as row (row.key)}
        {#if row.kind === "meter"}
          {@const historyKey = `${account.id}/${row.key}`}
          {@const open = openHistory === historyKey}
          <div class="row">
            <button
              type="button"
              class="history-toggle"
              aria-expanded={open}
              aria-label={m.agentsmeter_history_toggle({ limit: row.label })}
              onclick={() => (openHistory = open ? null : historyKey)}
            ></button>
            <span class="label">
              {row.label}
              <span class="chevron" class:open aria-hidden="true">
                <ChevronRightIcon size={11} strokeWidth={2} />
              </span>
            </span>
            <span class="bar" aria-hidden="true" style:--tick-color={tickColor(row, account.stale)}>
              {#each ticks as tick (tick)}
                <span class="tick" class:on={tick < row.filled}></span>
              {/each}
              {#if row.pace !== undefined}
                <span class="pace" style:left={`calc(${row.pace}% - 1px)`}></span>
              {/if}
            </span>
            <span class="pct num" style:color={percentColor(row, account.stale)}
              >{Math.round(row.percent)}%</span
            >
            <span class="reset num">
              {#if row.reset !== undefined}
                <span class="sr-only">{m.agentsmeter_resets_in()}</span>{row.reset}
              {:else}
                <span aria-hidden="true">–</span>
              {/if}
            </span>
            {#if row.todayDelta !== undefined && !account.stale}
              <span class="today num">{m.agentsmeter_today_delta({ delta: Math.round(row.todayDelta) })}</span>
            {/if}
          </div>
          {#if open}
            <LimitHistory
              accountId={account.id}
              resource={row.key}
              label={row.label}
              fetchedAt={account.fetchedAt}
              {timezone}
            />
          {/if}
        {:else}
          <div class="row kv">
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

  .updating {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 3px 9px 3px 7px;
    border-radius: 999px;
    background: var(--am-inset);
    color: var(--am-muted);
    font-size: 11px;
    font-weight: 500;
    white-space: nowrap;
    animation: am-fade-in 0.2s ease;
  }

  @keyframes am-fade-in {
    from {
      opacity: 0;
    }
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

  .account-label {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .account-name {
    font-size: 13px;
    color: var(--am-muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .here {
    flex: none;
    display: flex;
    color: var(--am-ink);
  }

  .switch {
    flex: none;
    min-height: 26px;
    padding: 0 11px;
    border: 0;
    border-radius: 999px;
    background: var(--am-inset);
    color: var(--am-ink);
    font: inherit;
    font-size: 12px;
    font-weight: 600;
    cursor: pointer;
    transition: opacity 0.15s ease;
  }

  .switch:disabled {
    cursor: default;
    opacity: 0.55;
  }

  .switch:focus-visible {
    outline: 2px solid var(--am-ink);
    outline-offset: 2px;
  }

  .switch-error {
    margin: 2px 0 4px;
    font-size: 12px;
    color: var(--am-hot);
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
    position: relative;
    display: grid;
    grid-template-columns: minmax(108px, auto) minmax(0, 1fr) 46px auto;
    grid-template-rows: auto auto;
    column-gap: 10px;
    align-items: center;
    padding: 5px 0;
  }

  .row.kv {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
  }

  .label {
    font-size: 14px;
    white-space: nowrap;
  }

  /* The whole row opens its history. */
  .history-toggle {
    position: absolute;
    inset: 0 -8px;
    z-index: 1;
    border: 0;
    border-radius: 10px;
    background: transparent;
    cursor: pointer;
    -webkit-tap-highlight-color: transparent;
  }

  .chevron {
    display: inline-block;
    vertical-align: -1px;
    color: var(--am-muted);
    transition: transform 0.18s ease;
  }

  .chevron.open {
    transform: rotate(90deg);
  }

  .bar {
    position: relative;
    height: 14px;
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
    bottom: -2px;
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
    display: flex;
    animation: am-spin 0.9s linear infinite;
  }

  @keyframes am-spin {
    to {
      transform: rotate(360deg);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .spin,
    .updating {
      animation: none;
    }

    .chevron {
      transition: none;
    }
  }

  @media (min-width: 1280px) {
    .card {
      padding: 16px 20px 8px;
    }

    .row {
      grid-template-columns: 116px minmax(0, 1fr) 48px 54px;
      column-gap: 12px;
    }
  }
</style>
