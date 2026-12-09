<script lang="ts">
  import type { DbMessage as Message } from "../../api/generated/index.js";
  import type { DbCallTiming as CallTiming, DbTurnTiming as TurnTiming } from "../../api/generated/index.js";
  import { formatTimestamp } from "../../utils/format.js";
  import { formatDuration } from "../../utils/duration.js";
  import { copyToClipboard } from "../../utils/clipboard.js";
  import { formatMessageForCopy } from "../../utils/copy-message.js";
  import { parseMessageContent, enrichSegments } from "../../utils/content-parser.js";
  import {
    messageToolCount,
    TOOL_GROUP_PAGE_CALLS,
    visibleToolGroupMessages,
  } from "../../utils/toolGroupVisibility.js";
  import { liveTick } from "../../stores/liveTick.svelte.js";
  import { sessionTiming } from "../../stores/sessionTiming.svelte.js";
  import { untrack } from "svelte";
  import MessageLinkButton from "./MessageLinkButton.svelte";
  import ToolBlock from "./ToolBlock.svelte";
  import ThinkingBlock from "./ThinkingBlock.svelte";
  import { collectSearchBlocks } from "../../search/block-text.js";
  import { searchCollapsed } from "../../search/component-state.js";
  import { inSessionSearch } from "../../stores/inSessionSearch.svelte.js";
  import { ui } from "../../stores/ui.svelte.js";
  import ParallelGroup from "./ParallelGroup.svelte";
  import SearchMatchCount from "./SearchMatchCount.svelte";
  import { CopyButton } from "@kenn-io/kit-ui";
  import { displayToolName } from "../../utils/toolDisplay.js";
  import { ChevronRightIcon, WrenchIcon } from "../../icons.js";
  import { m } from "../../i18n/index.js";

  interface Props {
    messages: Message[];
    timestamp: string;
    searchable?: boolean;
    sortNewestFirst?: boolean;
    divider?: { ordinal: number; label: string };
    open?: boolean;
    onToggle?: (open: boolean) => void;
    alwaysExpanded?: boolean;
    /** Calls shown before the "show more" footer. The list owns it so a
     *  group scrolled out of the virtual window keeps its expansion. */
    shownCalls?: number;
    /** The list follows the latest message and this group holds it. */
    revealLatest?: boolean;
  }

  let {
    messages,
    timestamp,
    searchable = false,
    sortNewestFirst = false,
    divider,
    open,
    onToggle,
    alwaysExpanded = false,
    shownCalls = $bindable(TOOL_GROUP_PAGE_CALLS),
    revealLatest = false,
  }: Props = $props();
  let copied = $state(false);
  let internalCollapsed = $state(true);
  let overrideSeq = $state(-1);

  let totalCalls = $derived(messages.reduce((n, message) => n + messageToolCount(message), 0));
  let label = $derived(m.tool_call_group_call_count({ count: totalCalls }));
  let displayMessages = $derived(sortNewestFirst ? [...messages].reverse() : messages);
  let matchCount = $derived(
    searchable
      ? messages.reduce((sum, message) => sum + inSessionSearch.countForOrdinal(message.ordinal), 0)
      : 0,
  );
  let hasCurrentMatch = $derived(
    searchable && messages.some((message) => inSessionSearch.currentOrdinal === message.ordinal),
  );
  let userCollapsed = $derived(open !== undefined ? !open : internalCollapsed);
  let collapsed = $derived(
    totalCalls <= 1 || alwaysExpanded || revealLatest
      ? false
      : searchCollapsed(
          userCollapsed,
          hasCurrentMatch,
          inSessionSearch.navigationRevision,
          overrideSeq,
        ),
  );

  function toggleGroup() {
    const sel = window.getSelection();
    if (sel && sel.toString().length > 0) return;
    const nextCollapsed = !collapsed;
    overrideSeq = inSessionSearch.navigationRevision;
    if (nextCollapsed && revealLatest) ui.setFollowLatest(false);
    setOpen(!nextCollapsed);
  }

  function setOpen(nextOpen: boolean) {
    if (onToggle) onToggle(nextOpen);
    else internalCollapsed = !nextOpen;
  }

  // Find needs every call rendered to reveal a match, and a jump or keyboard
  // step to a hidden message shows the group down to that message.
  let visibleMessages = $derived.by(() => {
    if (inSessionSearch.isActive) return displayMessages;
    const visible = visibleToolGroupMessages(displayMessages, shownCalls);
    const selected = ui.selectedOrdinal;
    const selectedIndex = selected === null
      ? -1
      : displayMessages.findIndex((message) => message.ordinal === selected);
    return selectedIndex >= visible.length ? displayMessages.slice(0, selectedIndex + 1) : visible;
  });
  let visibleCalls = $derived(visibleMessages.reduce((n, message) => n + messageToolCount(message), 0));
  let hiddenCalls = $derived(totalCalls - visibleCalls);
  let nextPageCalls = $derived(Math.min(TOOL_GROUP_PAGE_CALLS, hiddenCalls));
  let firstPage = $derived(visibleToolGroupMessages(displayMessages, TOOL_GROUP_PAGE_CALLS));
  let canShowFewer = $derived(!inSessionSearch.isActive && visibleMessages.length > firstPage.length);

  // While the list follows the latest message, new calls must stay in view.
  // The group opens for good rather than only while following, so it does
  // not shrink under the reader when they scroll up and following stops.
  $effect(() => {
    if (revealLatest) {
      if (!sortNewestFirst && shownCalls < totalCalls) shownCalls = totalCalls;
      if (userCollapsed) untrack(() => setOpen(true));
    }
  });

  function showFewer() {
    // Following would open the group again at once, so collapsing it stops
    // following, as a pointer press on the list already does.
    if (revealLatest) ui.setFollowLatest(false);
    shownCalls = TOOL_GROUP_PAGE_CALLS;
    // A selected call past the first page holds the group open; collapsing
    // drops that selection so the group can close.
    const selected = displayMessages.findIndex((message) => message.ordinal === ui.selectedOrdinal);
    if (selected >= firstPage.length) ui.selectedOrdinal = null;
  }

  function soloDurationLabel(
    ct: CallTiming | undefined,
    turn: TurnTiming | undefined,
    msg: Message,
  ): string | undefined {
    if (ct?.duration_ms != null) return formatDuration(ct.duration_ms);
    if (sessionTiming.timing?.running && turn != null && turn.duration_ms == null) {
      const startMs = new Date(turn.started_at ?? msg.timestamp).getTime();
      const elapsed = Number.isNaN(startMs) ? 0 : Math.max(0, liveTick.now - startMs);
      return m.tool_call_group_running_duration({ duration: formatDuration(elapsed) });
    }
    return undefined;
  }

  function isRunningTurn(msg: Message): boolean {
    if (!sessionTiming.timing?.running) return false;
    const turn = sessionTiming.index.turnByMessage.get(msg.id);
    return turn != null && turn.duration_ms == null;
  }

  let copyTimer: ReturnType<typeof setTimeout>;
  async function handleCopy() {
    const combined = messages.map((message) => formatMessageForCopy(message)).join("\n\n");
    const ok = await copyToClipboard(combined);
    if (ok) {
      clearTimeout(copyTimer);
      copied = true;
      copyTimer = setTimeout(() => { copied = false; }, 1500);
    }
  }
</script>

<!-- A single call is just its row; a summary line and branch only frame a run. -->
<div class="tool-group" class:solo={totalCalls <= 1} class:collapsed>
  {#if collapsed && divider}
    <div class="read-progress-divider" role="separator" aria-label={m.read_progress_boundary()}>{divider.label}</div>
  {/if}
  {#if totalCalls > 1}
  <div class="tool-group-header">
    <button
      type="button"
      class="tool-group-toggle"
      aria-expanded={!collapsed}
      onclick={toggleGroup}
    >
      <span class="tool-icon"><WrenchIcon size="12" strokeWidth="2" aria-hidden="true" /></span>
      <span class="group-label">{label}</span>
      <span class="group-chevron" class:open={!collapsed}>
        <ChevronRightIcon size="12" strokeWidth="2.2" aria-hidden="true" />
      </span>
      {#if collapsed && matchCount > 0}
        <SearchMatchCount count={matchCount} />
      {/if}
    </button>
    <CopyButton
      revealOnHover
      {copied}
      ariaLabel={m.tool_call_group_copy_tool_calls()}
      copiedAriaLabel={m.tool_call_group_copied_tool_calls()}
      title={m.tool_call_group_copy_tool_calls()}
      copiedTitle={m.tool_call_group_copied()}
      onclick={handleCopy}
    />
    <span class="group-timestamp">{formatTimestamp(timestamp, ui.alwaysShowYear)}</span>
  </div>
  {/if}
  {#if !collapsed}
  <div class="tool-group-body">
    {#each visibleMessages as message (message.ordinal)}
      {#if divider?.ordinal === message.ordinal}
        <div class="read-progress-divider" role="separator" aria-label={m.read_progress_boundary()}>{divider.label}</div>
      {/if}
      {@const calls = message.tool_calls ?? []}
      {@const turn = sessionTiming.index.turnByMessage.get(message.id)}
      <div class="group-member" data-message-ordinal={message.ordinal}>
        {#snippet memberLink()}
          <span class="member-link"><MessageLinkButton sessionId={message.session_id} ordinal={message.ordinal} /></span>
        {/snippet}
        {#if ui.isBlockVisible("thinking")}
          {#each collectSearchBlocks(message).filter((block) => block.kind === "thinking") as block (block.key)}
            <ThinkingBlock content={block.text} searchKey={searchable ? block.key : undefined} />
          {/each}
        {/if}
        {#if calls.length === 1}
          {@const soloCall = calls[0]!}
          <ToolBlock sessionId={message.session_id} ordinal={message.ordinal}
            toolCall={soloCall}
            content=""
            label={displayToolName(soloCall)}
            durationLabel={soloDurationLabel(
              sessionTiming.index.callByToolUseID.get(soloCall.tool_use_id ?? ""),
              turn,
              message,
            )}
            isRunning={isRunningTurn(message)}
            searchScope={searchable ? { ordinal: message.ordinal, callIdx: 0 } : undefined}
            headerActions={memberLink}
          />
        {:else if calls.length >= 2}
          <ParallelGroup sessionId={message.session_id} ordinal={message.ordinal}
            toolCalls={calls}
            callTimingByID={sessionTiming.index.callByToolUseID}
            isRunning={isRunningTurn(message)}
            searchOrdinal={searchable ? message.ordinal : undefined}
            headerActions={memberLink}
          />
        {:else}
          {#each enrichSegments(parseMessageContent(message), message.tool_calls).filter((s) => s.type === "tool") as seg, segIdx (`${message.id}-${segIdx}`)}
            <ToolBlock sessionId={message.session_id} ordinal={message.ordinal}
              content={seg.content}
              label={seg.label}
              toolCall={seg.toolCall}
              searchScope={searchable ? { ordinal: message.ordinal, callIdx: `seg${segIdx}` } : undefined}
              headerActions={segIdx === 0 ? memberLink : undefined}
            />
          {/each}
        {/if}
      </div>
    {/each}
  </div>
  {#if divider && !visibleMessages.some((message) => message.ordinal === divider?.ordinal)}
    <div class="read-progress-divider" role="separator" aria-label={m.read_progress_boundary()}>{divider.label}</div>
  {/if}
  {#if hiddenCalls > 0 || canShowFewer}
    <!-- Paging only changes what this group shows, so it does not reach the
         row's click handler and move the message selection. -->
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="group-more" onclick={(event) => event.stopPropagation()}>
      {#if hiddenCalls > 0}
        <button type="button" class="group-more-btn" onclick={() => { shownCalls = visibleCalls + TOOL_GROUP_PAGE_CALLS; }}>
          {m.tool_call_group_show_more({ count: nextPageCalls })}
        </button>
        <button type="button" class="group-more-btn" onclick={() => { shownCalls = totalCalls; }}>
          {m.tool_call_group_show_all({ count: totalCalls })}
        </button>
      {/if}
      {#if canShowFewer}
        <button type="button" class="group-more-btn" onclick={showFewer}>
          {m.tool_call_group_show_fewer()}
        </button>
      {/if}
    </div>
  {/if}
  {/if}
</div>

<style>
  /* A run of calls on the page, no card: a summary line, then its rows
     hanging from a rounded branch line. */
  .tool-group { padding: 2px 0; }
  .tool-group-header { display: flex; align-items: center; gap: 6px; min-height: 24px; }
  .tool-group-toggle {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-height: 24px;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    text-align: left;
    border-radius: var(--radius-sm);
    cursor: pointer;
    user-select: text;
    transition: color var(--ui-duration-fast);
  }
  .tool-group-toggle:hover,
  .tool-group-toggle:focus-visible,
  .tool-group-toggle[aria-expanded="true"] {
    color: var(--text-primary);
  }
  .tool-icon { display: flex; align-items: center; flex-shrink: 0; color: var(--text-muted); transition: color var(--ui-duration-fast); }
  .tool-group-toggle:hover .tool-icon,
  .tool-group-toggle:focus-visible .tool-icon,
  .tool-group-toggle[aria-expanded="true"] .tool-icon { color: inherit; }
  .group-label { font-size: 12.5px; font-weight: 500; color: inherit; }
  .group-chevron {
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    color: var(--text-muted);
    transition: transform 0.15s, color var(--ui-duration-fast);
  }
  .tool-group-toggle:hover .group-chevron,
  .tool-group-toggle:focus-visible .group-chevron,
  .tool-group-toggle[aria-expanded="true"] .group-chevron { color: inherit; }
  .group-chevron.open { transform: rotate(90deg); }
  @media (prefers-reduced-motion: reduce) {
    .group-chevron { transition: none; }
  }
  .group-timestamp { font-size: 12px; color: var(--text-muted); margin-left: auto; font-variant-numeric: tabular-nums; opacity: 0; transition: opacity var(--ui-duration-fast); }
  .tool-group:hover .group-timestamp, .tool-group:focus-within .group-timestamp { opacity: 1; }
  @media (hover: none) { .group-timestamp { opacity: 1; } }
  .tool-group:hover > .tool-group-header :global(.kit-copy-btn),
  .tool-group-header:focus-within :global(.kit-copy-btn) { opacity: 1; }
  /* Consecutive tool rows touch and use the tighter row padding from
     ToolBlock, so a run of calls reads as one unit beside the prose. */
  .tool-group-body {
    display: flex; flex-direction: column; gap: 0;
    padding-left: 16px;
    --tool-row-pad-block: 2px;
    --tool-row-copy-trim: -1px;
  }
  .group-member { position: relative; }
  .group-member:hover .member-link :global(.message-link-btn),
  .group-member:focus-within .member-link :global(.message-link-btn) { opacity: 1; }
  .solo .tool-group-body { padding-left: 0; }
  .solo .group-member::before, .solo .group-member::after { content: none; }
  /* Branch line: a rail down the run with a rounded elbow into each row's
     middle (rows are 24px). */
  .group-member::before,
  .group-member:not(:last-child)::after {
    content: "";
    position: absolute;
    left: -9px;
    pointer-events: none;
  }
  .group-member::before {
    top: 0;
    width: 8px;
    height: 12px;
    border-left: 1px solid var(--border-default);
    border-bottom: 1px solid var(--border-default);
    border-bottom-left-radius: var(--radius-sm);
  }
  /* Clip the elbow's left edge where ::after already draws the vertical
     rail, so translucent --border-default doesn't double-composite. */
  .group-member:not(:last-child)::before {
    clip-path: inset(0 0 0 1px);
  }
  .group-member:not(:last-child)::after {
    top: 0;
    bottom: 0;
    border-left: 1px solid var(--border-default);
  }
  /* The link sits in the first row's action column, beside the input copy
     button, and takes the same trim so it does not set the row height. */
  .member-link { display: flex; flex: 0 0 auto; margin-block: var(--tool-row-copy-trim, 0); margin-right: 4px; }
  .group-more { display: flex; gap: 16px; padding: 4px 10px 2px; }
  .group-more-btn {
    font-family: var(--font-mono); font-size: 11px; color: var(--accent-blue);
    border-radius: var(--radius-sm); transition: color 0.1s;
  }
  .group-more-btn:hover { color: var(--text-primary); text-decoration: underline; }
  .read-progress-divider {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 4px 0 6px;
    color: var(--accent-blue);
    font-size: 11px;
    font-weight: var(--font-weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  .read-progress-divider::before,
  .read-progress-divider::after {
    content: "";
    height: 1px;
    flex: 1;
    background: color-mix(in srgb, var(--accent-blue) 35%, transparent);
  }
  .tool-group-body :global(.tool-block) { margin: 0; }
</style>
