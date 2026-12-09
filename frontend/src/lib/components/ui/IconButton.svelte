<!--
  Square icon-only button in the app's look: muted at rest, raised to primary
  ink on a quiet fill on hover. Takes kit-ui IconButton's props, including
  attachments, so a call site moves over by changing its import.
-->
<script module lang="ts">
  export type IconButtonSize = "sm" | "md";
  export type IconButtonTone = "neutral" | "danger" | "info";
</script>

<script lang="ts">
  import type { Snippet } from "svelte";
  import type { Attachment } from "svelte/attachments";

  interface Props {
    ariaLabel: string;
    title?: string;
    size?: IconButtonSize;
    /** `danger` reddens the icon; `info` marks a pressed or active toggle. */
    tone?: IconButtonTone;
    disabled?: boolean;
    ariaExpanded?: boolean;
    ariaControls?: string;
    ariaKeyshortcuts?: string;
    ariaPressed?: boolean;
    onclick?: ((event: MouseEvent) => void) | undefined;
    children: Snippet;
    class?: string;
    [attachment: symbol]: Attachment<HTMLButtonElement>;
  }

  let {
    ariaLabel,
    title = undefined,
    size = "md",
    tone = "neutral",
    disabled = false,
    ariaExpanded = undefined,
    ariaControls = undefined,
    ariaKeyshortcuts = undefined,
    ariaPressed = undefined,
    onclick = undefined,
    children,
    class: className = "",
    ...attachments
  }: Props = $props();
</script>

<button
  type="button"
  class={["ui-icon-button", `ui-icon-button--${size}`, `ui-icon-button--${tone}`, className]}
  aria-label={ariaLabel}
  {title}
  {disabled}
  aria-expanded={ariaExpanded}
  aria-controls={ariaControls}
  aria-keyshortcuts={ariaKeyshortcuts}
  aria-pressed={ariaPressed}
  {onclick}
  {...attachments}
>
  {@render children()}
</button>

<style>
  .ui-icon-button {
    display: inline-grid;
    flex-shrink: 0;
    place-items: center;
    width: 28px;
    height: 28px;
    padding: 0;
    border: none;
    border-radius: var(--ui-radius-control);
    color: var(--text-muted);
    background: transparent;
    cursor: pointer;
    transition:
      background var(--ui-duration-fast) var(--ui-ease),
      color var(--ui-duration-fast) var(--ui-ease);
  }

  .ui-icon-button--sm {
    width: 24px;
    height: 24px;
    border-radius: var(--radius-sm);
  }

  .ui-icon-button:hover:not(:disabled),
  .ui-icon-button[aria-expanded="true"] {
    color: var(--text-primary);
    background: var(--ui-hover);
  }

  .ui-icon-button:active:not(:disabled) {
    transform: var(--press-transform);
  }

  .ui-icon-button--info,
  .ui-icon-button[aria-pressed="true"] {
    color: var(--text-primary);
    background: var(--ui-selected);
  }

  .ui-icon-button--danger,
  .ui-icon-button--danger:hover:not(:disabled) {
    color: var(--accent-red);
  }

  .ui-icon-button:disabled {
    cursor: not-allowed;
    opacity: var(--opacity-disabled);
  }

  @media (prefers-reduced-motion: reduce) {
    .ui-icon-button {
      transition: none;
    }
  }
</style>
