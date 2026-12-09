<script lang="ts">
  import type { Snippet } from "svelte";
  import type { DbToolCall as ToolCall } from "../../api/generated/index.js";
  import type { DbCallTiming as CallTiming } from "../../api/generated/index.js";
  import ToolBlock from "./ToolBlock.svelte";
  import { formatDuration } from "../../utils/duration.js";
  import { displayToolName } from "../../utils/toolDisplay.js";
  import { m } from "../../i18n/index.js";

  interface Props {
    sessionId?: string;
    ordinal?: number;
    toolCalls: ToolCall[];
    callTimingByID?: Map<string, CallTiming>;
    isRunning?: boolean;
    searchOrdinal?: number;
    /** Controls for the first call's header row; see ToolBlock. */
    headerActions?: Snippet;
  }

  let {
    sessionId, ordinal, toolCalls,
    callTimingByID,
    isRunning = false,
    searchOrdinal,
    headerActions,
  }: Props = $props();

</script>

<div class="parallel-group">
  <div class="pg-header">
    <span class="pg-label">{m.parallel_group_label()}</span>
    <span class="pg-count">{m.parallel_group_call_count({ count: toolCalls.length })}</span>
    <span class="pg-spacer"></span>
    {#if isRunning}
      <span class="pg-running">{m.parallel_group_running()}</span>
    {/if}
  </div>
  <div class="pg-members">
    {#each toolCalls as toolCall, i (toolCall.tool_use_id || `idx:${i}`)}
      {@const ct = callTimingByID?.get(toolCall.tool_use_id ?? "")}
      {@const dur = ct?.duration_ms != null ? formatDuration(ct.duration_ms) : undefined}
      <ToolBlock {sessionId} {ordinal}
        {toolCall}
        content=""
        label={displayToolName(toolCall)}
        durationLabel={dur}
        inGroup={true}
        headerActions={i === 0 ? headerActions : undefined}
        searchScope={searchOrdinal === undefined ? undefined : { ordinal: searchOrdinal, callIdx: i }}
      />
    {/each}
  </div>
</div>

<style>
  /* Calls made together: a summary line with the members hanging from a
     rounded branch line, as in ToolCallGroup. */
  .parallel-group {
    margin: 2px 0;
    padding: 0;
  }
  /* Same header voice as ToolCallGroup's "3 tool calls": a 12px semibold
     sans label with the count in muted ink beside it. */
  .pg-header {
    display: flex;
    align-items: baseline;
    gap: 6px;
    min-height: 24px;
    align-items: center;
    padding: 0;
    font-family: var(--font-sans);
    font-size: 12.5px;
    color: var(--text-muted);
  }
  .pg-label { color: var(--text-secondary); font-weight: 500; }
  .pg-count {
    color: var(--text-muted);
    font-variant-numeric: tabular-nums;
  }
  .pg-spacer { flex: 1; }
  .pg-running {
    color: var(--running-fg);
    font-size: 11px;
    animation: duration-pulse 1.6s ease-in-out infinite;
  }
  /* Members pack as tightly as tool-group rows (see ToolBlock). */
  .pg-members {
    padding-left: 16px;
    --tool-row-pad-block: 2px;
    --tool-row-copy-trim: -1px;
  }
  .pg-members > :global(*) { position: relative; margin: 0; }
  .pg-members > :global(*::before),
  .pg-members > :global(*:not(:last-child)::after) {
    content: "";
    position: absolute;
    left: -9px;
    pointer-events: none;
  }
  .pg-members > :global(*::before) {
    top: 0;
    width: 8px;
    height: 12px;
    border-left: 1px solid var(--border-default);
    border-bottom: 1px solid var(--border-default);
    border-bottom-left-radius: var(--radius-sm);
  }
  /* Clip the elbow's left edge where ::after already draws the vertical
     rail, so translucent --border-default doesn't double-composite. */
  .pg-members > :global(*:not(:last-child)::before) {
    clip-path: inset(0 0 0 1px);
  }
  .pg-members > :global(*:not(:last-child)::after) {
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--border-default);
  }
</style>
