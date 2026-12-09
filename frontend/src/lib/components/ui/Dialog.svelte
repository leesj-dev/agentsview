<!--
  Modal dialog in the app's look, built on Bits UI Dialog, which owns focus
  trapping, Escape, outside clicks, scroll locking, and the dialog semantics.
  It is open for as long as it is mounted: callers render it inside an
  `{#if}` and unmount it from `onclose`, the same contract as kit-ui Modal,
  whose props it takes.

  The panel has no header band: a plain title and a close button sit over
  the body, and the footer holds the actions on the right.
-->
<script module lang="ts">
  export type DialogTone = "neutral" | "info" | "success" | "warning" | "danger";
</script>

<script lang="ts">
  import { overlayScrollbars } from "@kenn-io/kit-ui";
  import { Dialog } from "bits-ui";
  import type { Snippet } from "svelte";
  import { XIcon } from "../../icons.js";
  import IconButton from "./IconButton.svelte";

  interface Props {
    title?: string;
    /** Colors the title for a status dialog, such as a destructive confirm. */
    tone?: DialogTone;
    onclose?: () => void;
    /** Defaults to true when there is no footer to close from. */
    closable?: boolean;
    closeLabel?: string;
    closeOnOverlayClick?: boolean;
    width?: string;
    maxWidth?: string;
    /** Accessible name when the dialog has no visible title. */
    ariaLabel?: string;
    children?: Snippet;
    footer?: Snippet;
  }

  let {
    title = undefined,
    tone = "neutral",
    onclose = undefined,
    closable = undefined,
    closeLabel = "Close",
    closeOnOverlayClick = true,
    width = "auto",
    maxWidth = "min(480px, calc(100vw - 32px))",
    ariaLabel = undefined,
    children,
    footer,
  }: Props = $props();

  const showClose = $derived(closable ?? !footer);
  let bodyHost = $state<HTMLElement | null>(null);
</script>

<Dialog.Root
  open={true}
  onOpenChange={(open) => {
    if (!open) onclose?.();
  }}
>
  <Dialog.Portal>
    <Dialog.Overlay class="ui-dialog-overlay" />
    <Dialog.Content
      bind:ref={bodyHost}
      class="ui-dialog"
      tabindex={-1}
      aria-label={title ? undefined : ariaLabel}
      data-kit-tone={tone === "neutral" ? undefined : tone}
      interactOutsideBehavior={closeOnOverlayClick ? "close" : "ignore"}
      onOpenAutoFocus={(event) => {
        // Focus starts on the panel, as with kit-ui Modal, so the close
        // button does not open with a focus ring. Tab moves into the dialog.
        event.preventDefault();
        bodyHost?.focus();
      }}
      style="width: {width}; max-width: {maxWidth};"
    >
      {#if title || showClose}
        <div class="ui-dialog__header">
          {#if title}
            <Dialog.Title class="ui-dialog__title">{title}</Dialog.Title>
          {/if}
          {#if showClose}
            <IconButton size="sm" class="ui-dialog__close" ariaLabel={closeLabel} onclick={() => onclose?.()}>
              <XIcon size="14" aria-hidden="true" />
            </IconButton>
          {/if}
        </div>
      {/if}
      {#if children}
        <div class="ui-dialog__body" {@attach overlayScrollbars({ axis: "both", host: bodyHost ?? undefined })}>
          {@render children()}
        </div>
      {/if}
      {#if footer}
        <div class="ui-dialog__footer">
          {@render footer()}
        </div>
      {/if}
    </Dialog.Content>
  </Dialog.Portal>
</Dialog.Root>

<style>
  :global(.ui-dialog-overlay) {
    position: fixed;
    /* kit-ui-check-ignore: the app's dialog is Bits UI Dialog, which replaces kit-ui Modal by design. */
    inset: 0;
    z-index: var(--z-overlay);
    background: var(--overlay-bg);
  }

  :global(.ui-dialog) {
    position: fixed;
    top: 50%;
    left: 50%;
    z-index: var(--z-overlay);
    display: flex;
    flex-direction: column;
    max-height: calc(100svh - 64px);
    translate: -50% -50%;
    border: 1px solid var(--border-popover);
    border-radius: var(--ui-radius-dialog);
    color: var(--text-primary);
    background: var(--bg-modal);
    box-shadow: var(--ui-shadow-popover);
    outline: none;
  }

  :global(.ui-dialog:focus-visible) {
    outline: none;
  }

  :global(.ui-dialog[data-state="open"]) {
    animation: ui-dialog-in var(--ui-duration) var(--ui-ease);
  }

  .ui-dialog__header {
    display: flex;
    flex-shrink: 0;
    align-items: center;
    gap: var(--space-5);
    padding: 16px 16px 8px 20px;
  }

  :global(.ui-dialog__title) {
    min-width: 0;
    font-size: var(--font-size-lg);
    font-weight: var(--font-weight-medium);
    line-height: 1.3;
    color: var(--text-primary);
  }

  :global(.ui-dialog[data-kit-tone]) :global(.ui-dialog__title) {
    color: var(--kit-tone-ink);
  }

  .ui-dialog__header :global(.ui-dialog__close) {
    margin-left: auto;
  }

  .ui-dialog__body {
    min-height: 0;
    padding: 8px 20px 16px;
    overflow: auto;
  }

  .ui-dialog__header + .ui-dialog__body {
    padding-top: 0;
  }

  .ui-dialog__footer {
    display: flex;
    flex-shrink: 0;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-4);
    padding: 12px 16px 16px;
  }

  @keyframes ui-dialog-in {
    from {
      opacity: 0;
      scale: 0.98;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    :global(.ui-dialog[data-state="open"]) {
      animation: none;
    }
  }
</style>
