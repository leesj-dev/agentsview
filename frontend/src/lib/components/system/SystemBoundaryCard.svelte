<script lang="ts">
  import { overlayScrollbars } from "@kenn-io/kit-ui";
  import { ChevronRightIcon } from "../../icons.js";
  import { m } from "../../i18n/index.js";
  import { ui } from "../../stores/ui.svelte.js";
  import { formatTimestamp } from "../../utils/format.js";
  import { blockKey } from "../../search/block-text.js";
  import { searchBlock } from "../../search/session-block.svelte.js";
  import { searchCollapsed } from "../../search/component-state.js";
  import { inSessionSearch } from "../../stores/inSessionSearch.svelte.js";
  import { isHookProblem } from "../../utils/messages.js";

  interface Props {
    subtype: string;
    content: string;
    timestamp: string;
    ordinal?: number;
  }
  let { subtype, content, timestamp, ordinal }: Props = $props();
  // In-session search opens a peer message whose text holds the current
  // match; a click after that navigation takes precedence again.
  let searchKey = $derived(subtype === "peer_message" && ordinal !== undefined ? blockKey(ordinal, "system", 0) : undefined);
  let userCollapsed = $state(true);
  let overrideSeq = $state(-1);
  let open = $derived(!searchCollapsed(
    userCollapsed, inSessionSearch.isCurrentBlock(searchKey),
    inSessionSearch.navigationRevision, overrideSeq,
  ));

  const LABELS: Record<string, string> = $derived({
    continuation: m.system_boundary_continuation(),
    resume: m.system_boundary_resume(),
    interrupted: m.system_boundary_interrupted(),
    task_notification: m.system_boundary_task_notification(),
    stop_hook: m.system_boundary_stop_hook(),
    peer_message: m.system_boundary_peer_message(),
    stop_hook_summary: m.system_boundary_stop_hook_summary(),
    hook_cancelled: m.system_boundary_hook_cancelled(),
    hook_success: m.system_boundary_hook_success(),
    hook_additional_context: m.system_boundary_hook_success(),
  });

  let label = $derived(LABELS[subtype] ?? subtype);
  // A hook that failed or blocked reads as a warning, so it stands out
  // among the quiet rows routine notices use.
  let warning = $derived(isHookProblem(subtype, content ?? ""));
  let preview = $derived.by(() => {
    const text = (content ?? "").trim();
    if (!text) return "";
    const firstLine = text.split("\n")[0] ?? "";
    return firstLine.length > 140
      ? firstLine.slice(0, 140) + "…"
      : firstLine;
  });
</script>

<!-- A system notice is one quiet work row, its label alone. Opened, its
     time and text show below it. -->
<div
  class="system-boundary"
  class:open
  class:warning
  title={m.system_boundary_title({ subtype })}
>
  {#if preview}
    <button
      type="button"
      class="system-boundary-row"
      aria-expanded={open}
      aria-label={`${label}: ${m.system_boundary_show_content()}`}
      onclick={() => {
        userCollapsed = open;
        overrideSeq = inSessionSearch.navigationRevision;
      }}
    >
      {@render rowText()}
      <ChevronRightIcon class="system-boundary-chevron" size="13" strokeWidth="2" aria-hidden="true" />
    </button>
    {#if open}
      <div class="system-boundary-details">
        {#if timestamp}
          <time class="timestamp" datetime={timestamp}>{formatTimestamp(timestamp, ui.alwaysShowYear)}</time>
        {/if}
        <pre {@attach searchBlock(searchKey)} {@attach overlayScrollbars({ axis: "x" })}>{content}</pre>
      </div>
    {/if}
  {:else}
    <div class="system-boundary-row">{@render rowText()}</div>
  {/if}
</div>

{#snippet rowText()}
  <span class="label">{label}</span>
{/snippet}

<style>
  .system-boundary {
    display: flex;
    flex-direction: column;
    font-size: 13px;
    color: var(--text-muted);
  }
  .system-boundary-row {
    display: inline-flex;
    align-self: flex-start;
    align-items: center;
    gap: 6px;
    max-width: 100%;
    min-height: 24px;
    padding: 0;
    border: none;
    background: transparent;
    font: inherit;
    color: inherit;
    text-align: left;
    transition: color var(--ui-duration-fast) var(--ui-ease);
  }
  button.system-boundary-row {
    cursor: pointer;
  }
  button.system-boundary-row:hover,
  button.system-boundary-row:focus-visible,
  .open button.system-boundary-row {
    color: var(--text-primary);
  }
  .label {
    font-weight: 500;
  }
  .warning .label {
    color: var(--accent-amber-ink);
  }
  .system-boundary-row :global(.system-boundary-chevron) {
    flex-shrink: 0;
    transition: transform var(--ui-duration) var(--ui-ease);
  }
  .open .system-boundary-row :global(.system-boundary-chevron) {
    transform: rotate(90deg);
  }
  .system-boundary-details {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 6px;
  }
  .timestamp {
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }
  pre {
    white-space: pre-wrap;
    margin: 0;
    padding: 10px 12px;
    font-size: 12px;
    color: var(--text-secondary);
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-lg);
    overflow-x: auto;
  }
  @media (prefers-reduced-motion: reduce) {
    .system-boundary-row,
    .system-boundary-row :global(.system-boundary-chevron) {
      transition: none;
    }
  }
</style>
