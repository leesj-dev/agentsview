<script lang="ts">
  import { DropdownMenu } from "bits-ui";
  import type { Snippet } from "svelte";
  import type { ClassValue } from "svelte/elements";

  interface Props {
    ariaLabel?: string;
    title?: string;
    disabled?: boolean;
    class?: ClassValue;
    /** Drop the default outlined look; the caller styles the button. */
    unstyled?: boolean;
    ref?: HTMLButtonElement | null;
    children?: Snippet;
  }

  let {
    ariaLabel,
    title,
    disabled = false,
    class: className = "",
    unstyled = false,
    ref = $bindable(null),
    children,
  }: Props = $props();
</script>

<DropdownMenu.Trigger
  bind:ref
  class={[!unstyled && "ui-menu__trigger", className]}
  aria-label={ariaLabel}
  {title}
  {disabled}
>
  {@render children?.()}
</DropdownMenu.Trigger>

<style>
  :global(.ui-menu__trigger) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    height: 28px;
    padding: 0 10px;
    border: 1px solid var(--border-default);
    border-radius: var(--ui-radius-control);
    font: inherit;
    font-size: var(--font-size-sm);
    color: var(--text-primary);
    background: var(--bg-surface);
    cursor: pointer;
    transition: background var(--ui-duration-fast) var(--ui-ease);
  }

  :global(.ui-menu__trigger:hover:not(:disabled)),
  :global(.ui-menu__trigger[data-state="open"]) {
    background: var(--ui-hover);
  }

  :global(.ui-menu__trigger:disabled) {
    cursor: not-allowed;
    opacity: var(--opacity-disabled);
  }
</style>
