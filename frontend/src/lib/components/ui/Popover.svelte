<!--
  Click-to-open floating panel, built on Bits UI Popover, which owns the
  trigger's expanded state, focus, dismissal on Escape or an outside click,
  and positioning that stays inside the viewport. `trigger` is the button's
  content; `children` is the panel's.
-->
<script lang="ts">
  import { Popover } from "bits-ui";
  import type { Snippet } from "svelte";
  import type { ClassValue } from "svelte/elements";

  interface Props {
    open?: boolean;
    trigger: Snippet;
    children: Snippet;
    triggerClass?: ClassValue;
    triggerTitle?: string;
    triggerLabel?: string;
    class?: ClassValue;
    ariaLabel?: string;
    align?: "start" | "center" | "end";
    side?: "top" | "bottom" | "left" | "right";
    onopenchange?: (open: boolean) => void;
  }

  let {
    open = $bindable(false),
    trigger,
    children,
    triggerClass = "",
    triggerTitle,
    triggerLabel,
    class: className = "",
    ariaLabel,
    align = "start",
    side = "bottom",
    onopenchange,
  }: Props = $props();
</script>

<Popover.Root bind:open onOpenChange={(next) => onopenchange?.(next)}>
  <Popover.Trigger class={["ui-popover__trigger", triggerClass]} title={triggerTitle} aria-label={triggerLabel}>
    {@render trigger()}
  </Popover.Trigger>
  <Popover.Portal>
    <Popover.Content
      class={["ui-popover", "kit-popover-card", className]}
      aria-label={ariaLabel}
      {side}
      {align}
      sideOffset={6}
      collisionPadding={8}
      preventScroll={false}
      onOpenAutoFocus={(event) => event.preventDefault()}
    >
      {@render children()}
    </Popover.Content>
  </Popover.Portal>
</Popover.Root>

<style>
  :global(.ui-popover__trigger) {
    font: inherit;
    color: inherit;
    background: none;
    border: none;
    padding: 0;
    cursor: pointer;
  }

  :global(.ui-popover) {
    z-index: var(--z-popover);
    max-width: min(480px, calc(100vw - 16px));
    max-height: min(420px, var(--bits-popover-content-available-height, 420px));
    overflow: auto;
    outline: none;
    transform-origin: var(--bits-popover-content-transform-origin);
    animation: ui-popover-in var(--ui-duration-fast) var(--ui-ease);
  }

  @keyframes ui-popover-in {
    from {
      opacity: 0;
      transform: scale(0.97);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    :global(.ui-popover) {
      animation: none;
    }
  }
</style>
