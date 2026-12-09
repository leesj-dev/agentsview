<!--
  Hover and focus tooltip in the app's look, built on Bits UI Tooltip, which
  owns the delays, dismissal, positioning, and aria-describedby wiring. The
  trigger is a span around `children`; `focusable` puts it in the tab order
  for text that has no control of its own. `class` styles the floating
  tooltip, as with kit-ui, which renders in a portal outside the caller. Takes the kit-ui Tooltip props
  the app uses. Focus anywhere inside the trigger opens it at once.
-->
<script lang="ts">
  import { Tooltip } from "bits-ui";
  import type { Snippet } from "svelte";

  interface Props {
    text?: string;
    /** Rich content in place of `text`. */
    content?: Snippet;
    children: Snippet;
    focusable?: boolean;
    align?: "start" | "center" | "end";
    side?: "top" | "bottom" | "right";
    openDelayMs?: number;
    class?: string;
  }

  let {
    text = undefined,
    content = undefined,
    children,
    focusable = false,
    align = "center",
    side = "bottom",
    openDelayMs = 250,
    class: className = "",
  }: Props = $props();

  // Focus anywhere inside the trigger opens the tooltip at once, so a
  // control wrapped by it (a rate button, a link) still shows the text to
  // keyboard users. Hover keeps Bits UI's delay.
  let open = $state(false);
</script>

<Tooltip.Provider delayDuration={openDelayMs}>
  <Tooltip.Root bind:open>
    <Tooltip.Trigger>
      {#snippet child({ props })}
        <!-- A focusable trigger lets keyboard users reach the tooltip text. -->
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <span
          {...props}
          class="ui-tooltip-trigger"
          tabindex={focusable ? 0 : undefined}
          onfocusin={() => (open = true)}
          onfocusout={() => (open = false)}
        >
          {@render children()}
        </span>
      {/snippet}
    </Tooltip.Trigger>
    <Tooltip.Portal>
      <!-- kit-ui-check-ignore: the app's tooltip is Bits UI Tooltip, which replaces kit-ui Tooltip by design; Bits UI leaves the role to the caller. -->
      <Tooltip.Content role="tooltip" class={["ui-tooltip", "kit-popover-card", className]} {side} {align} sideOffset={8} collisionPadding={8}>
        {#if content}
          {@render content()}
        {:else}
          {text}
        {/if}
      </Tooltip.Content>
    </Tooltip.Portal>
  </Tooltip.Root>
</Tooltip.Provider>

<style>
  .ui-tooltip-trigger {
    display: inline;
  }

  :global(.ui-tooltip) {
    z-index: var(--z-tooltip);
    max-width: min(320px, calc(100vw - 16px));
    padding: 6px 10px;
    font-size: var(--font-size-sm);
    line-height: 1.45;
    color: var(--text-primary);
    overflow-wrap: anywhere;
  }
</style>
