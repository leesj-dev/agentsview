<!--
  Focused mode folds a turn's intermediate work (tool calls, thinking,
  progress notes) into this one line under the prompt. Pressing it shows
  that turn's work in place; pressing again folds it.
-->
<script lang="ts">
  import type { TurnWork } from "../../utils/transcript-mode.js";
  import { formatDuration } from "../../utils/duration.js";
  import { ChevronRightIcon } from "../../icons.js";
  import { m } from "../../i18n/index.js";

  interface Props {
    work: TurnWork;
    expanded: boolean;
    ontoggle: () => void;
  }

  let { work, expanded, ontoggle }: Props = $props();

  const label = $derived.by(() => {
    const ms = new Date(work.endedAt).getTime() - new Date(work.startedAt).getTime();
    return Number.isFinite(ms) && ms >= 1000
      ? m.transcript_worked_for({ duration: formatDuration(ms), count: work.steps })
      : m.transcript_worked_steps({ count: work.steps });
  });
</script>

<div class="turn-work" class:expanded>
  <button
    type="button"
    class="turn-work-toggle"
    aria-expanded={expanded}
    onclick={(event) => {
      event.stopPropagation();
      ontoggle();
    }}
  >
    <span>{label}</span>
    <ChevronRightIcon class="turn-work-chevron" size="13" strokeWidth="2" aria-hidden="true" />
  </button>
</div>

<style>
  .turn-work {
    display: flex;
    align-items: center;
    gap: var(--space-5);
    margin-top: 8px;
  }

  /* A hairline closes the folded region, as in the reference design. */
  .turn-work::after {
    content: "";
    flex: 1;
    height: 1px;
    background: var(--border-muted);
  }

  .turn-work-toggle {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    height: 24px;
    padding: 0 6px;
    margin-left: -6px;
    border: none;
    border-radius: var(--radius-sm);
    font: inherit;
    font-size: var(--font-size-sm);
    color: var(--text-muted);
    background: transparent;
    cursor: pointer;
    transition:
      color var(--ui-duration-fast) var(--ui-ease),
      background var(--ui-duration-fast) var(--ui-ease);
  }

  .turn-work-toggle:hover {
    color: var(--text-primary);
    background: var(--ui-hover);
  }

  .turn-work-toggle :global(.turn-work-chevron) {
    transition: transform var(--ui-duration) var(--ui-ease);
  }

  .expanded .turn-work-toggle :global(.turn-work-chevron) {
    transform: rotate(90deg);
  }

  @media (prefers-reduced-motion: reduce) {
    .turn-work-toggle,
    .turn-work-toggle :global(.turn-work-chevron) {
      transition: none;
    }
  }
</style>
