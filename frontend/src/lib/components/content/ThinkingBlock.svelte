<script lang="ts">
  import { searchBlock } from "../../search/session-block.svelte.js";
  import { searchCollapsed } from "../../search/component-state.js";
  import { inSessionSearch } from "../../stores/inSessionSearch.svelte.js";
  import SearchMatchCount from "./SearchMatchCount.svelte";
  import { ChevronRightIcon } from "../../icons.js";
  import { m } from "../../i18n/index.js";

  interface Props {
    content: string;
    searchKey?: string;
  }

  let { content, searchKey }: Props = $props();
  let userCollapsed = $state(true);
  let overrideSeq = $state(-1);
  let collapsed = $derived(searchCollapsed(
    userCollapsed, inSessionSearch.isCurrentBlock(searchKey),
    inSessionSearch.navigationRevision, overrideSeq,
  ));
</script>

<div class="thinking-block">
  <button
    class="thinking-header"
    aria-expanded={!collapsed}
    onclick={() => {
      userCollapsed = !collapsed;
      overrideSeq = inSessionSearch.navigationRevision;
    }}
  >
    <span class="thinking-label">{m.thinking_block_label()}</span>
    <span class="thinking-chevron" class:open={!collapsed}>
      <ChevronRightIcon size="12" aria-hidden="true" />
    </span>
    <SearchMatchCount {searchKey} />
  </button>
  {#if !collapsed}
    <div
      class="thinking-content"
      {@attach searchBlock(searchKey)}
    >{content}</div>
  {/if}
</div>

<style>
  /* Reasoning is a work row like a tool call: a 24px "Thinking" line in
     muted ink. Opened, the reasoning reads as quiet prose hung under the
     label, with no card around it. */
  .thinking-header {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 24px;
    padding: 2px 0;
    width: 100%;
    text-align: left;
    font-size: 13px;
    font-weight: 500;
    color: var(--text-muted);
    border-radius: var(--radius-sm);
    transition: color var(--ui-duration-fast);
  }

  .thinking-header:hover,
  .thinking-header:focus-visible,
  .thinking-header[aria-expanded="true"] {
    color: var(--text-primary);
  }

  .thinking-chevron {
    display: inline-flex;
    align-items: center;
    transition: transform 0.15s;
    color: inherit;
  }

  .thinking-chevron.open {
    transform: rotate(90deg);
  }

  .thinking-content {
    margin: 4px 0;
    font-size: 13px;
    color: var(--text-muted);
    white-space: pre-wrap;
    word-wrap: break-word;
    line-height: 1.625;
  }
</style>
