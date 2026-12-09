<!--
  Text button in the app's look. Takes kit-ui Button's props, so a call site
  moves over by changing its import.

  Surfaces: `outline` is a hairline-bordered button for ordinary actions,
  `soft` a filled quiet button, `solid` the panel's main action. A solid
  neutral or info button is the monochrome primary; a solid danger button
  keeps the red fill. On outline and soft, danger colors the label and info
  marks the chosen option with the selected fill.
-->
<script module lang="ts">
  export type ButtonTone = "neutral" | "danger" | "info";
  export type ButtonSurface = "outline" | "soft" | "solid";
  export type ButtonSize = "sm" | "md";
</script>

<script lang="ts">
  import { Spinner } from "@kenn-io/kit-ui";
  import type { Snippet } from "svelte";

  interface Props {
    tone?: ButtonTone;
    surface?: ButtonSurface;
    size?: ButtonSize;
    type?: "button" | "submit" | "reset";
    /** Ignored while `busy` is set: a busy button stays focusable. */
    disabled?: boolean;
    /** Dims the label under a centered spinner and ignores clicks. */
    busy?: boolean;
    /** Accessible name while busy; falls back to `ariaLabel`, then `label`. */
    busyLabel?: string | undefined;
    title?: string | undefined;
    ariaLabel?: string | undefined;
    ariaDescribedby?: string | undefined;
    label?: string;
    ariaExpanded?: boolean;
    class?: string;
    onclick?: ((event: MouseEvent) => void) | undefined;
    children?: Snippet;
    trailing?: Snippet;
  }

  let {
    tone = "neutral",
    surface = "outline",
    size = "md",
    type = "button",
    disabled = false,
    busy = false,
    busyLabel = undefined,
    title = undefined,
    ariaLabel = undefined,
    ariaDescribedby = undefined,
    label = undefined,
    ariaExpanded = undefined,
    class: className = "",
    onclick = undefined,
    children,
    trailing,
  }: Props = $props();

  const SPINNER_SIZE: Record<ButtonSize, number> = { sm: 10, md: 12 };
  const busyName = $derived(busyLabel ?? ariaLabel ?? label);

  function handleClick(event: MouseEvent) {
    if (busy) {
      event.preventDefault();
      return;
    }
    onclick?.(event);
  }
</script>

<button
  {type}
  class={["ui-button", `ui-button--${tone}`, `ui-button--${surface}`, `ui-button--${size}`, className]}
  class:ui-button--busy={busy}
  disabled={disabled && !busy}
  {title}
  aria-expanded={ariaExpanded}
  aria-label={busy ? busyName : ariaLabel}
  aria-describedby={ariaDescribedby}
  aria-disabled={busy || undefined}
  aria-busy={busy || undefined}
  onclick={handleClick}
>
  {#if children}
    {@render children()}
  {/if}
  {#if label}
    <span class="ui-button__label">{label}</span>
  {/if}
  {#if trailing}
    {@render trailing()}
  {/if}
  {#if busy}
    <span class="ui-button__busy"><Spinner size={SPINNER_SIZE[size]} label={busyName} /></span>
  {/if}
</button>

<style>
  .ui-button {
    --ui-button-ink: var(--text-primary);
    position: relative;
    display: inline-flex;
    flex-shrink: 0;
    align-items: center;
    justify-content: center;
    gap: 6px;
    height: 28px;
    padding: 0 10px;
    border: 1px solid transparent;
    border-radius: var(--ui-radius-control);
    font: inherit;
    font-size: var(--font-size-md);
    font-weight: var(--font-weight-medium);
    line-height: 1;
    white-space: nowrap;
    color: var(--ui-button-ink);
    background: transparent;
    cursor: pointer;
    transition:
      background var(--ui-duration-fast) var(--ui-ease),
      border-color var(--ui-duration-fast) var(--ui-ease),
      color var(--ui-duration-fast) var(--ui-ease),
      opacity var(--ui-duration-fast) var(--ui-ease);
  }

  .ui-button:active:not(:disabled, [aria-disabled="true"]) {
    transform: var(--press-transform);
  }

  .ui-button:disabled {
    cursor: not-allowed;
    opacity: var(--opacity-disabled);
  }

  .ui-button--sm {
    height: 24px;
    padding: 0 8px;
    gap: 4px;
    border-radius: var(--radius-sm);
    font-size: var(--font-size-sm);
  }

  .ui-button--danger {
    --ui-button-ink: var(--accent-red);
  }

  .ui-button--outline {
    border-color: var(--border-default);
  }

  .ui-button--outline:hover:not(:disabled) {
    background: var(--ui-hover);
  }

  .ui-button--soft {
    background: var(--ui-hover);
  }

  .ui-button--soft:hover:not(:disabled) {
    background: var(--ui-selected);
  }

  .ui-button--info:is(.ui-button--outline, .ui-button--soft) {
    background: var(--ui-selected);
  }

  .ui-button--solid {
    color: var(--ui-primary-foreground);
    background: var(--ui-primary);
  }

  .ui-button--solid.ui-button--danger {
    color: var(--accent-red-foreground);
    background: var(--accent-red);
  }

  .ui-button--solid:hover:not(:disabled) {
    opacity: 0.9;
  }

  .ui-button :global(svg) {
    flex-shrink: 0;
    opacity: 0.8;
  }

  .ui-button--busy > :not(.ui-button__busy) {
    opacity: 0.35;
  }

  .ui-button--busy {
    cursor: progress;
  }

  .ui-button__busy {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
  }

  @media (prefers-reduced-motion: reduce) {
    .ui-button {
      transition: none;
    }
  }
</style>
