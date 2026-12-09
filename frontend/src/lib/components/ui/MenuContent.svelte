<!--
  The floating menu panel. Shared item styles live here so every menu,
  dropdown or context, looks the same.
-->
<script lang="ts">
  import { DropdownMenu } from "bits-ui";
  import type { Snippet } from "svelte";
  import { getMenuContext, pointAnchor } from "./menu.js";

  interface Props {
    ariaLabel: string;
    class?: string;
    children: Snippet;
  }

  let { ariaLabel, class: className = "", children }: Props = $props();

  // Menus leave the page scrollable and clickable, as kit-ui menus did:
  // Bits UI's scroll lock also blocks pointer events outside the menu, so
  // a second click on the trigger could not close it.
  const menu = getMenuContext();
  let contentEl = $state<HTMLElement | null>(null);
  const customAnchor = $derived(menu.anchor ? pointAnchor(menu.anchor) : null);

  // A context menu has no trigger to return to. Focus goes back to the
  // row it opened from, unless the chosen action already moved it (a
  // rename field, an editor).
  // A context menu opens on the first action, so Shift+F10 users can act
  // at once, as with a keyboard-opened dropdown.
  function handleOpenAutoFocus(event: Event): void {
    if (!menu.anchor) return;
    event.preventDefault();
    contentEl?.querySelector<HTMLElement>('[role^="menuitem"]:not([data-disabled])')?.focus();
  }

  function handleCloseAutoFocus(event: Event): void {
    if (!menu.anchor) return;
    event.preventDefault();
    const active = document.activeElement;
    if (!active || active === document.body) menu.returnFocus?.focus();
  }
</script>

<DropdownMenu.Portal>
  <DropdownMenu.Content
    bind:ref={contentEl}
    class={["ui-menu", "kit-popover-card", className]}
    aria-label={ariaLabel}
    align={menu.align}
    {customAnchor}
    sideOffset={menu.anchor ? 0 : 4}
    onOpenAutoFocus={handleOpenAutoFocus}
    onCloseAutoFocus={handleCloseAutoFocus}
    oncontextmenu={menu.anchor ? (event: MouseEvent) => event.preventDefault() : undefined}
    collisionPadding={8}
    loop
    preventScroll={false}
  >
    {@render children()}
  </DropdownMenu.Content>
</DropdownMenu.Portal>

<style>
  :global(.ui-menu) {
    z-index: var(--z-popover);
    min-width: 200px;
    max-width: min(360px, calc(100vw - 16px));
    max-height: min(480px, var(--bits-dropdown-menu-content-available-height, 480px));
    overflow-y: auto;
    padding: 4px;
    font-size: var(--font-size-sm);
    color: var(--text-primary);
    outline: none;
    transform-origin: var(--bits-dropdown-menu-content-transform-origin);
    animation: ui-menu-in var(--ui-duration-fast) var(--ui-ease);
  }

  :global(.ui-menu__item) {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-height: 28px;
    padding: 4px 8px;
    border: none;
    border-radius: var(--radius-sm);
    font: inherit;
    text-align: left;
    text-decoration: none;
    color: inherit;
    background: transparent;
    cursor: pointer;
    outline: none;
    user-select: none;
  }

  :global(.ui-menu__item[data-highlighted]) {
    background: var(--ui-hover);
  }

  :global(.ui-menu__item[data-disabled]) {
    cursor: not-allowed;
    opacity: var(--opacity-disabled);
  }

  :global(.ui-menu__item--danger) {
    color: var(--accent-red);
  }

  :global(.ui-menu__icon),
  :global(.ui-menu__indicator) {
    display: inline-grid;
    flex-shrink: 0;
    place-items: center;
    width: 14px;
    height: 14px;
    color: var(--text-muted);
  }

  :global(.ui-menu__indicator) {
    color: var(--text-primary);
  }

  :global(.ui-menu__icon:not([data-filled])) {
    display: none;
  }

  :global(.ui-menu__label) {
    flex: 1;
    min-width: 0;
  }

  :global(.ui-menu__trailing) {
    margin-left: auto;
    padding-left: 12px;
    color: var(--text-muted);
    font-size: var(--font-size-xs);
  }

  :global(.ui-menu__radio-content) {
    flex: 1;
    min-width: 0;
  }

  :global(.ui-menu__separator) {
    height: 1px;
    margin: 4px -4px;
    background: var(--border-muted);
  }

  :global(.ui-menu__heading) {
    padding: 6px 8px 2px;
    font-size: var(--font-size-xs);
    color: var(--text-muted);
  }

  @keyframes ui-menu-in {
    from {
      opacity: 0;
      transform: scale(0.97);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    :global(.ui-menu) {
      animation: none;
    }
  }
</style>
