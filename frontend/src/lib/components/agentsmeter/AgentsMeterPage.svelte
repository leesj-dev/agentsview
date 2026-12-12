<!--
  agentsmeter: a phone-first page with the plan limits of every coding-agent
  account and today's tokens and cost. It renders without the app chrome so
  it works as an installed home screen app. On a phone it has Limits and
  Tokens tabs; on a wide screen both show side by side.
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { getBasePath } from "../../stores/router.svelte.js";
  import { m } from "../../i18n/index.js";
  import "./fonts.css";
  import { AgentsMeterStore } from "./agentsmeter.svelte.js";
  import AuthPrompt from "./AuthPrompt.svelte";
  import { applyInstallableHead } from "./installable.js";
  import LimitsCard from "./LimitsCard.svelte";
  import { buildProviders, distributeColumns } from "./limits.js";
  import ModelsCard from "./ModelsCard.svelte";
  import TokensCard from "./TokensCard.svelte";
  import { ageSince } from "./tokens.js";

  interface Props {
    store?: AgentsMeterStore;
  }

  let { store = new AgentsMeterStore() }: Props = $props();

  type Tab = "limits" | "tokens";
  // ?tab=tokens opens the Tokens tab, so a bookmark or home screen shortcut
  // can land there.
  let tab: Tab = $state(
    new URLSearchParams(window.location.search).get("tab") === "tokens" ? "tokens" : "limits",
  );

  const WIDE_QUERY = "(min-width: 1280px)";
  let desktop = $state(false);
  let now = $state(Date.now());

  onMount(() => {
    document.title = "agentsmeter";
    applyInstallableHead(document, getBasePath());

    const media = window.matchMedia(WIDE_QUERY);
    desktop = media.matches;
    const onMedia = (event: MediaQueryListEvent) => (desktop = event.matches);
    media.addEventListener("change", onMedia);

    // Countdowns tick only while the page is showing; a hidden page runs
    // nothing, and coming back re-reads stored data when it has gone stale.
    let ticker: ReturnType<typeof setInterval> | undefined;
    const stopTicker = () => {
      if (ticker !== undefined) clearInterval(ticker);
      ticker = undefined;
    };
    const startTicker = () => {
      stopTicker();
      ticker = setInterval(() => (now = Date.now()), 30_000);
    };
    const onVisibility = () => {
      if (document.visibilityState === "visible") {
        now = Date.now();
        startTicker();
        void store.onVisible();
      } else {
        stopTicker();
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    if (document.visibilityState === "visible") startTicker();

    void store.open();

    return () => {
      media.removeEventListener("change", onMedia);
      document.removeEventListener("visibilitychange", onVisibility);
      stopTicker();
    };
  });

  // Ages and countdowns are measured from the moment the data arrived.
  $effect(() => {
    void [store.limits, store.series, store.syncHost];
    now = Date.now();
  });

  async function refreshAll(): Promise<void> {
    now = Date.now();
    await store.refreshAll();
    now = Date.now();
  }

  let limits = $derived(store.limits);
  let providers = $derived(limits ? buildProviders(limits.accounts, now) : []);
  let columns = $derived(distributeColumns(providers, desktop ? 2 : 1));
  let refreshing = $derived(store.refreshing || store.limits?.source.refreshing === true);

  // What the user can do about a limits source that is not delivering data.
  let problem = $derived.by(() => {
    const source = limits?.source;
    if (!source) return null;
    const detail = source.message;
    switch (source.outcome) {
      case "off":
        return m.agentsmeter_limits_off();
      case "no_data":
        return m.agentsmeter_limits_no_data();
      case "config_error":
        return m.agentsmeter_limits_config_error({ detail });
      case "failed":
        return m.agentsmeter_limits_failed({ detail });
      case "unknown_schema":
        return m.agentsmeter_limits_unknown_schema({ schema: source.schema, detail });
      default:
        return null;
    }
  });

  function ageText(iso: string): string {
    const age = ageSince(iso, now);
    if (!age) return "";
    switch (age.unit) {
      case "now":
        return m.agentsmeter_age_now();
      case "minutes":
        return m.agentsmeter_age_minutes({ count: age.count });
      case "hours":
        return m.agentsmeter_age_hours({ count: age.count });
      case "days":
        return m.agentsmeter_age_days({ count: age.count });
    }
  }

  let syncLine = $derived.by(() => {
    const host = store.syncHost;
    if (!host) return null;
    const age = ageText(host.last_sync);
    return {
      failing: host.last_error !== "",
      text: host.last_error
        ? m.agentsmeter_sync_error({ host: host.host, age })
        : m.agentsmeter_synced({ host: host.host, age }),
    };
  });

  const tabs: Tab[] = ["limits", "tokens"];

  function onTabKeydown(event: KeyboardEvent): void {
    const at = tabs.indexOf(tab);
    let next = at;
    if (event.key === "ArrowRight") next = (at + 1) % tabs.length;
    else if (event.key === "ArrowLeft") next = (at + tabs.length - 1) % tabs.length;
    else return;
    event.preventDefault();
    tab = tabs[next]!;
    document.getElementById(`am-tab-${tab}`)?.focus();
  }
</script>

<div class="am">
  <main class="page">
    <header>
      <div class="bar">
        <h1>agentsmeter</h1>
        <button
          type="button"
          class="refresh"
          aria-label={m.agentsmeter_refresh_all()}
          onclick={() => void refreshAll()}
        >
          <svg
            class:spin={refreshing || store.seriesLoading}
            width="19"
            height="19"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"><path d="M20 11a8 8 0 1 0-2.3 5.7"></path><path d="M20 4v7h-7"></path></svg
          >
          <span class="refresh-text" aria-hidden="true">{m.agentsmeter_refresh_all()}</span>
        </button>
      </div>
      {#if !desktop}
        <div class="tabs" role="tablist" aria-label={m.agentsmeter_tabs_label()}>
          <span
            class="tab-thumb"
            aria-hidden="true"
            style:transform={`translateX(${tab === "tokens" ? "100%" : "0%"})`}
          ></span>
          {#each tabs as id (id)}
            <button
              type="button"
              role="tab"
              id={`am-tab-${id}`}
              aria-selected={tab === id}
              aria-controls={`am-panel-${id}`}
              tabindex={tab === id ? 0 : -1}
              onclick={() => (tab = id)}
              onkeydown={onTabKeydown}
            >
              {id === "limits" ? m.agentsmeter_tab_limits() : m.agentsmeter_tab_tokens()}
            </button>
          {/each}
        </div>
      {/if}
    </header>

    {#if store.needsAuth}
      <AuthPrompt />
    {:else}
      <div class="panels">
        {#if desktop || tab === "tokens"}
          <div
            class="panel tokens"
            role={desktop ? undefined : "tabpanel"}
            id="am-panel-tokens"
            aria-labelledby={desktop ? undefined : "am-tab-tokens"}
          >
            {#if desktop}
              <div class="section-head">
                <h2>{m.agentsmeter_tab_tokens()}</h2>
                {#if syncLine}<span class="sync" class:failing={syncLine.failing}>{syncLine.text}</span>{/if}
              </div>
            {/if}
            <TokensCard {store} {desktop} />
            <ModelsCard {store} />
            {#if !desktop && syncLine}
              <p class="sync" class:failing={syncLine.failing}>{syncLine.text}</p>
            {/if}
          </div>
        {/if}

        {#if desktop || tab === "limits"}
          <div
            class="panel limits"
            role={desktop ? undefined : "tabpanel"}
            id="am-panel-limits"
            aria-labelledby={desktop ? undefined : "am-tab-limits"}
          >
            {#if desktop}
              <div class="section-head"><h2>{m.agentsmeter_tab_limits()}</h2></div>
            {/if}

            {#if store.limitsError}
              <div class="notice error" role="alert">
                <span>{m.agentsmeter_limits_load_error({ error: store.limitsError })}</span>
                <button type="button" onclick={() => void store.loadLimits()}>{m.agentsmeter_retry()}</button>
              </div>
            {/if}
            {#if problem}
              <p class="notice" role="status">{problem}</p>
            {/if}
            {#if limits?.source.refresh_error}
              <p class="subtle">{m.agentsmeter_refresh_error({ error: limits.source.refresh_error })}</p>
            {/if}

            {#if limits && providers.length === 0 && limits.source.outcome === "ok" && !refreshing}
              <p class="subtle">{m.agentsmeter_limits_empty()}</p>
            {/if}

            <div class="columns" class:two={desktop}>
              {#each columns as column, c (c)}
                <div class="column">
                  {#each column as provider (provider.kind)}
                    <LimitsCard
                      {provider}
                      refreshing={provider.manualRefresh && refreshing}
                      onrefresh={() => void store.refreshLimits()}
                    />
                  {/each}
                </div>
              {/each}
            </div>
          </div>
        {/if}
      </div>
    {/if}
  </main>
</div>

<style>
  :global(html:has(.am)) {
    height: auto;
    min-height: 100lvh;
    overflow-x: hidden;
    overflow-y: auto;
    -webkit-overflow-scrolling: touch;
    background-color: #eceef2;
    background-image: radial-gradient(130% 55% at 50% -12%, #c9dcff 0%, #e3eaf6 45%, #eceef2 75%);
  }

  :global(:root.dark:has(.am)) {
    background-color: #000000;
    background-image: radial-gradient(130% 55% at 50% -12%, #4a1e08 0%, #160904 45%, #000 75%);
  }

  :global(body:has(.am)),
  :global(#app:has(.am)) {
    height: auto;
    min-height: 100lvh;
    overflow: visible;
    background: transparent;
  }

  .am {
    /* Light theme. */
    --am-ground: radial-gradient(130% 55% at 50% -12%, #c9dcff 0%, #e3eaf6 45%, #eceef2 75%);
    --am-ink: #111318;
    --am-on-ink: #eceef2;
    --am-muted: #5f6470;
    --am-hair: rgba(17, 19, 24, 0.1);
    --am-surface: linear-gradient(180deg, rgba(250, 251, 253, 0.6) 0%, rgba(226, 232, 242, 0.5) 100%);
    --am-wash: radial-gradient(120% 110% at 70% 0%, rgba(96, 150, 255, 0.1) 0%, rgba(96, 150, 255, 0.03) 55%, rgba(96, 150, 255, 0) 100%);
    --am-card-shadow:
      inset 0 1px 0 rgba(255, 255, 255, 0.95), inset 0 -1px 0 rgba(20, 30, 60, 0.07),
      0 0 0 1px rgba(255, 255, 255, 0.55), 0 2px 4px rgba(20, 30, 60, 0.06),
      0 20px 36px -20px rgba(20, 30, 60, 0.5);
    --am-chip: linear-gradient(180deg, #ffffff, #eef0f4);
    --am-chip-shadow: inset 0 1px 0 #ffffff, 0 6px 14px -8px rgba(20, 30, 60, 0.45);
    --am-inset: rgba(17, 19, 24, 0.05);
    --am-seg-on: linear-gradient(180deg, #ffffff, #f3f4f7);
    --am-seg-shadow: 0 2px 6px -2px rgba(20, 30, 60, 0.3);
    --am-tick-on: #007aff;
    --am-tick-off: rgba(17, 19, 24, 0.18);
    --am-pace: #111318;
    --am-warn: #b45309;
    --am-hot: #dc2626;
    --am-tip-bg: #111318;
    --am-tip-ink: #f4f4f2;
    --am-tip-border: rgba(17, 19, 24, 0.08);

    position: relative;
    width: 100%;
    min-height: 100lvh;
    overflow-x: hidden;
    background: var(--am-ground);
    color: var(--am-ink);
    font-family: "Geist", system-ui, -apple-system, sans-serif;
    font-feature-settings: normal;
    line-height: 1.5;
  }

  :global(:root.dark) .am {
    --am-ground: radial-gradient(130% 55% at 50% -12%, #4a1e08 0%, #160904 45%, #000 75%);
    --am-ink: #f4f4f2;
    --am-on-ink: #000000;
    --am-muted: #9c9c98;
    --am-hair: rgba(255, 255, 255, 0.12);
    --am-surface: linear-gradient(180deg, rgba(44, 44, 44, 0.78) 0%, rgba(16, 16, 16, 0.72) 100%);
    --am-wash: radial-gradient(120% 110% at 70% 0%, rgba(255, 110, 50, 0.11) 0%, rgba(255, 110, 50, 0.04) 55%, rgba(255, 110, 50, 0) 100%);
    --am-card-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.07), 0 18px 30px -18px rgba(0, 0, 0, 0.9);
    --am-chip: linear-gradient(180deg, #262626, #151515);
    --am-chip-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.08), 0 6px 14px -6px rgba(0, 0, 0, 0.8);
    --am-inset: rgba(255, 255, 255, 0.07);
    --am-seg-on: linear-gradient(180deg, #3a3a3a, #262626);
    --am-seg-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.1);
    --am-tick-on: #0a84ff;
    --am-tick-off: rgba(255, 255, 255, 0.18);
    --am-pace: #f4f4f2;
    --am-warn: #ffb224;
    --am-hot: #ff5c47;
    --am-tip-bg: rgba(32, 32, 34, 0.94);
    --am-tip-ink: #f4f4f2;
    --am-tip-border: rgba(255, 255, 255, 0.14);
  }

  .page {
    box-sizing: border-box;
    width: 100%;
    max-width: 560px;
    min-height: 100%;
    margin: 0 auto;
    padding: calc(18px + env(safe-area-inset-top)) calc(16px + env(safe-area-inset-right))
      calc(32px + env(safe-area-inset-bottom)) calc(16px + env(safe-area-inset-left));
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  header {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 6px 4px 4px;
  }

  .bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  h1 {
    margin: 0;
    font-family: "Gloock", Georgia, serif;
    font-size: 32px;
    font-weight: 400;
    line-height: 1;
    letter-spacing: -0.01em;
  }

  .refresh {
    width: 44px;
    height: 44px;
    border-radius: 22px;
    border: 0;
    padding: 0;
    background: var(--am-chip);
    box-shadow: var(--am-chip-shadow);
    color: inherit;
    font: inherit;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    -webkit-tap-highlight-color: transparent;
  }

  .refresh-text {
    display: none;
  }

  .tabs {
    position: relative;
    display: flex;
    padding: 4px;
    border-radius: 999px;
    background: var(--am-inset);
  }

  .tab-thumb {
    position: absolute;
    top: 4px;
    bottom: 4px;
    left: 4px;
    width: calc(50% - 4px);
    border-radius: 999px;
    background: var(--am-seg-on);
    box-shadow: var(--am-seg-shadow);
    pointer-events: none;
    transition: transform 0.26s cubic-bezier(0.22, 1, 0.36, 1);
  }

  .tabs button {
    position: relative;
    z-index: 1;
    flex: 1;
    min-height: 44px;
    padding: 0 20px;
    border: 0;
    border-radius: 999px;
    background: transparent;
    color: var(--am-muted);
    font: inherit;
    font-size: 15px;
    font-weight: 600;
    cursor: pointer;
    transition: color 0.18s ease;
    -webkit-tap-highlight-color: transparent;
  }

  .tabs button[aria-selected="true"] {
    color: var(--am-ink);
  }

  .panels {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 14px;
    min-width: 0;
    animation: amPanelIn 0.22s cubic-bezier(0.22, 1, 0.36, 1);
  }

  @keyframes amPanelIn {
    from {
      opacity: 0;
      transform: translateY(6px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .tab-thumb,
    .tabs button {
      transition: none;
    }
    .panel {
      animation: none;
    }
  }

  .columns {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }

  .column {
    display: flex;
    flex-direction: column;
    gap: 14px;
    min-width: 0;
  }

  .notice {
    margin: 0;
    padding: 12px 16px;
    border-radius: 18px;
    font-size: 14px;
    background: var(--am-surface);
    box-shadow: var(--am-card-shadow);
    backdrop-filter: blur(18px) saturate(140%);
    -webkit-backdrop-filter: blur(18px) saturate(140%);
  }

  .notice.error {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    color: var(--am-hot);
  }

  .notice button {
    flex: none;
    min-height: 44px;
    padding: 0 8px;
    border: 0;
    background: transparent;
    color: var(--am-ink);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  .subtle {
    margin: 0 6px;
    font-size: 12px;
    color: var(--am-muted);
  }

  .sync {
    margin: 2px 6px 0;
    font-size: 12px;
    color: var(--am-muted);
  }

  .sync.failing {
    color: var(--am-warn);
  }

  .spin {
    animation: am-spin 0.9s linear infinite;
  }

  @keyframes am-spin {
    to {
      transform: rotate(360deg);
    }
  }

  .am :global(button:focus-visible) {
    outline: 2px solid #3b82f6;
    outline-offset: 3px;
  }

  @media (prefers-reduced-motion: reduce) {
    .spin {
      animation: none;
    }
  }

  @media (min-width: 1280px) {
    .am {
      --am-ground: radial-gradient(90% 60% at 50% -15%, #c9dcff 0%, #e3eaf6 45%, #eceef2 75%);
    }

    :global(:root.dark) .am {
      --am-ground: radial-gradient(90% 60% at 50% -15%, #4a1e08 0%, #160904 45%, #000 75%);
    }

    .page {
      max-width: none;
      padding: calc(28px + env(safe-area-inset-top)) 36px 36px;
      gap: 22px;
    }

    header {
      padding: 0;
    }

    h1 {
      font-size: 42px;
    }

    .refresh {
      width: auto;
      padding: 0 18px 0 14px;
      gap: 8px;
      font-size: 14px;
      font-weight: 500;
    }

    .refresh-text {
      display: inline;
    }

    .panels {
      display: grid;
      grid-template-columns: repeat(12, minmax(0, 1fr));
      gap: 28px;
      align-items: start;
    }

    .panel.tokens {
      grid-column: span 5;
    }

    .panel.limits {
      grid-column: span 7;
    }

    .section-head {
      display: flex;
      justify-content: space-between;
      align-items: baseline;
      margin: 0 6px;
    }

    .section-head h2 {
      margin: 0;
      font-size: 22px;
      font-weight: 500;
      letter-spacing: -0.02em;
    }

    .section-head .sync {
      margin: 0;
      font-size: 13px;
    }

    .columns.two {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 20px;
      align-items: start;
    }

    .column {
      gap: 20px;
    }
  }
</style>
