<!--
  A row of mutually exclusive options, built on Bits UI RadioGroup, which
  owns the radiogroup semantics and roving arrow-key selection. Segments
  share one width, and a single raised thumb slides behind the chosen one.
  Takes the kit-ui SegmentedControl props the app uses. The parent owns the
  value: a choice it does not apply (a failed save) leaves the control as
  it was.
-->
<script lang="ts">
  import { RadioGroup } from "bits-ui";
  import type { Snippet } from "svelte";
  import type { SegmentedControlOption } from "./segmented-control.js";

  interface Props {
    options: SegmentedControlOption[];
    value: string;
    onchange: (value: string) => void;
    ariaLabel?: string;
    /** Custom segment content; `option.label` stays the accessible name. */
    segment?: Snippet<[SegmentedControlOption, boolean]>;
    /** Stretch to the container width, segments sharing space equally. */
    block?: boolean;
    /** sm is 28px tall with 12px labels; md is 32px with 13px labels. */
    size?: "sm" | "md";
    disabled?: boolean;
    class?: string;
  }

  let {
    options,
    value,
    onchange,
    ariaLabel = undefined,
    segment = undefined,
    block = false,
    size = "sm",
    disabled = false,
    class: className = "",
  }: Props = $props();

  const selectedIndex = $derived(options.findIndex((option) => option.value === value));
  const selectedTone = $derived(selectedIndex === -1 ? undefined : options[selectedIndex]?.tone);
</script>

<RadioGroup.Root
  class={["ui-segmented", `ui-segmented--${size}`, { "ui-segmented--block": block }, className]}
  style="--ui-segmented-count: {Math.max(1, options.length)}; --ui-segmented-index: {Math.max(0, selectedIndex)}"
  orientation="horizontal"
  bind:value={
    () => value,
    (next) => {
      if (next !== value) onchange(next);
    }
  }
  {disabled}
  aria-label={ariaLabel}
>
  {#each options as option (option.value)}
    <RadioGroup.Item
      class="ui-segmented__btn"
      value={option.value}
      disabled={option.disabled}
      title={option.title}
      data-tone={option.tone}
      aria-label={segment ? option.label : undefined}
    >
      {#snippet children({ checked })}
        {#if segment}
          {@render segment(option, checked)}
        {:else}
          <span class="ui-segmented__label">{option.label}</span>
        {/if}
      {/snippet}
    </RadioGroup.Item>
  {/each}
  <!-- Last, so the segments keep their :first-child and :last-child. -->
  {#if selectedIndex !== -1}
    <span class="ui-segmented__thumb" data-tone={selectedTone} aria-hidden="true"></span>
  {/if}
</RadioGroup.Root>

<style>
  /* The thumb is the raised surface with a soft lift in light theme. Dark
     theme uses the shared strong-selection gray and its edge, a step above
     the track. */
  :global(:root) {
    --ui-segmented-thumb: var(--bg-surface);
    --ui-segmented-thumb-shadow: 0 1px 2px rgb(0 0 0 / 0.12); /* kit-ui-check-ignore: thumb lift, not a surface elevation */
    --ui-segmented-checked-ink: var(--text-primary);
  }

  :global(:root.dark) {
    --ui-segmented-thumb: var(--selected-strong-bg);
    --ui-segmented-thumb-shadow: var(--selected-strong-edge);
  }

  /* Sizes step 4px in height. The track takes the control corner, like
     every other control, and the segment's corner is that corner less the
     track padding, so the two curves stay concentric. */
  :global(.ui-segmented--sm) {
    --ui-segmented-height: 28px;
    --ui-segmented-pad: 2.5px; /* kit-ui-check-ignore: concentric inset for the 28px size */
    --ui-segmented-inline: 8px;
    --ui-segmented-font: 12px;
  }

  :global(.ui-segmented--md) {
    --ui-segmented-height: 32px;
    --ui-segmented-pad: 3px; /* kit-ui-check-ignore: concentric inset for the 32px size */
    --ui-segmented-inline: 9px; /* kit-ui-check-ignore: label inset for the 32px size */
    --ui-segmented-font: 13px;
  }

  /* Equal columns sized to the widest label, so the thumb moves by whole
     column widths. A container can set --ui-segmented-min-segment so
     controls stacked in one form share a segment width. */
  :global(.ui-segmented) {
    position: relative;
    box-sizing: border-box;
    display: inline-grid;
    grid-auto-flow: column;
    grid-auto-columns: minmax(var(--ui-segmented-min-segment, 0px), 1fr);
    align-items: stretch;
    height: var(--ui-segmented-height);
    padding: var(--ui-segmented-pad);
    --ui-segmented-radius: max(0px, calc(var(--ui-radius-control) - var(--ui-segmented-pad)));
    border-radius: var(--ui-radius-control);
    background: var(--ui-hover);
    isolation: isolate;
  }

  :global(.ui-segmented--block) {
    display: grid;
    width: 100%;
  }

  :global(.ui-segmented__thumb) {
    position: absolute;
    top: var(--ui-segmented-pad);
    bottom: var(--ui-segmented-pad);
    left: var(--ui-segmented-pad);
    z-index: -1;
    width: calc((100% - 2 * var(--ui-segmented-pad)) / var(--ui-segmented-count));
    border-radius: var(--ui-segmented-radius);
    background: var(--ui-segmented-thumb);
    box-shadow: var(--ui-segmented-thumb-shadow);
    transform: translateX(calc(var(--ui-segmented-index) * 100%));
    transition:
      transform 320ms cubic-bezier(0.32, 0.72, 0, 1),
      background var(--ui-duration-fast) var(--ui-ease);
    pointer-events: none;
  }

  :global(.ui-segmented__thumb[data-tone="danger"]) {
    background: var(--accent-red);
  }

  :global(.ui-segmented__btn) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: var(--space-2);
    min-width: 0;
    padding: 0 var(--ui-segmented-inline);
    border: 0;
    border-radius: var(--ui-segmented-radius);
    font: inherit;
    font-size: var(--ui-segmented-font);
    font-weight: 500;
    white-space: nowrap;
    color: var(--text-muted);
    background: transparent;
    cursor: pointer;
    transition: color 200ms var(--ui-ease);
  }

  :global(.ui-segmented__btn:hover:not([data-disabled]):not([data-state="checked"])) {
    color: color-mix(in srgb, var(--text-primary) 80%, transparent);
  }

  /* Stays at full strength when the whole control is disabled, so a
     read-only setting still shows which option is chosen. */
  :global(.ui-segmented__btn[data-state="checked"]) {
    color: var(--ui-segmented-checked-ink);
  }

  :global(.ui-segmented__btn[data-tone="danger"][data-state="checked"]) {
    color: var(--accent-red-foreground);
  }

  :global(.ui-segmented__btn:focus-visible) {
    outline: var(--focus-ring);
    outline-offset: 1px;
  }

  :global(.ui-segmented__btn[data-disabled]) {
    cursor: not-allowed;
  }

  :global(.ui-segmented__btn[data-disabled]:not([data-state="checked"])) {
    opacity: var(--opacity-disabled);
  }

  @media (prefers-reduced-motion: reduce) {
    :global(.ui-segmented__thumb),
    :global(.ui-segmented__btn) {
      transition: none;
    }
  }
</style>
