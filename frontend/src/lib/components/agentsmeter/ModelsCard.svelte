<!--
  The By model card: each of the top five models and an Other group, with its
  color from the chart, its share of the total and its amount in the metric
  shown.
-->
<script lang="ts">
  import { m } from "../../i18n/index.js";
  import type { AgentsMeterStore } from "./agentsmeter.svelte.js";
  import { formatMetric, formatShare, groupModels, metricValue } from "./tokens.js";

  interface Props {
    store: AgentsMeterStore;
  }

  let { store }: Props = $props();

  let metric = $derived(store.metric);
  let groups = $derived(
    groupModels(store.series?.models ?? [], metric, m.agentsmeter_other_models()).groups,
  );
  let total = $derived(groups.reduce((sum, group) => sum + metricValue(group, metric), 0));
</script>

{#if groups.length > 0}
  <section class="card" aria-label={m.agentsmeter_by_model()}>
    <h2>{m.agentsmeter_by_model()}</h2>
    <ul>
      {#each groups as group, i (group.name)}
        <li>
          <span
            class="dot"
            aria-hidden="true"
            style:background={group.other ? "var(--am-model-other)" : `var(--am-model-${i})`}
          ></span>
          <span class="name">{group.name}</span>
          <span class="share num">{formatShare(metricValue(group, metric), total)}</span>
          <span class="value num">{formatMetric(metricValue(group, metric), metric)}</span>
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .card {
    position: relative;
    overflow: hidden;
    border-radius: 28px;
    padding: 14px 18px 6px;
    background: var(--am-surface);
    box-shadow: var(--am-card-shadow);
    backdrop-filter: blur(18px) saturate(140%);
    -webkit-backdrop-filter: blur(18px) saturate(140%);
  }

  h2 {
    margin: 0 0 4px;
    font-size: 20px;
    font-weight: 500;
    letter-spacing: -0.02em;
    line-height: 1.2;
  }

  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li {
    display: grid;
    grid-template-columns: 12px minmax(0, 1fr) auto 64px;
    column-gap: 12px;
    align-items: center;
    min-height: 46px;
    border-top: 1px solid var(--am-hair);
  }

  li:first-child {
    border-top: 0;
  }

  .dot {
    width: 10px;
    height: 10px;
    border-radius: 3px;
  }

  .name {
    font-size: 15px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .num {
    font-variant-numeric: tabular-nums;
    letter-spacing: -0.03em;
  }

  .share {
    font-size: 13px;
    color: var(--am-muted);
  }

  .value {
    font-size: 17px;
    font-weight: 300;
    text-align: right;
  }

  @media (min-width: 1024px) {
    .card {
      padding: 14px 22px 6px;
    }

    li {
      grid-template-columns: 12px minmax(0, 1fr) auto 72px;
      min-height: 42px;
    }

    .name {
      font-size: 14px;
    }
  }
</style>
