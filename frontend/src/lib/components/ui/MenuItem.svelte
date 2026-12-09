<!--
  A menu action. With `checked` it becomes a checkbox item that stays a
  toggle for assistive tech; `onselect` runs either way. With `href` it is
  a link the browser follows after `onselect`.
-->
<script lang="ts">
  import { DropdownMenu } from "bits-ui";
  import type { Snippet } from "svelte";
  import type { ClassValue } from "svelte/elements";

  interface Props {
    onselect?: () => void;
    disabled?: boolean;
    closeOnSelect?: boolean;
    tone?: "neutral" | "danger";
    textValue?: string;
    class?: ClassValue;
    icon?: Snippet | undefined;
    trailing?: Snippet | undefined;
    /** Announced as the item's keyboard shortcut. */
    keyshortcuts?: string | undefined;
    checked?: boolean | undefined;
    href?: string | undefined;
    title?: string | undefined;
    testId?: string | undefined;
    children: Snippet;
  }

  let {
    onselect = () => {},
    disabled = false,
    closeOnSelect = true,
    tone = "neutral",
    textValue,
    class: className = "",
    icon,
    trailing,
    keyshortcuts,
    checked,
    href,
    title,
    testId,
    children,
  }: Props = $props();

  const classes = $derived(["ui-menu__item", `ui-menu__item--${tone}`, className]);
</script>

{#snippet body()}
  <span class="ui-menu__icon" data-filled={icon ? "" : undefined} aria-hidden="true">
    {@render icon?.()}
  </span>
  <span class="ui-menu__label">{@render children()}</span>
  {#if trailing}
    <span class="ui-menu__trailing" aria-hidden={keyshortcuts ? "true" : undefined}>
      {@render trailing()}
    </span>
  {/if}
{/snippet}

{#if href !== undefined}
  <DropdownMenu.Item
    class={classes}
    {disabled}
    {closeOnSelect}
    {textValue}
    {title}
    data-testid={testId}
    onSelect={() => onselect()}
  >
    {#snippet child({ props })}
      <a {...props} {href}>{@render body()}</a>
    {/snippet}
  </DropdownMenu.Item>
{:else if checked === undefined}
  <DropdownMenu.Item
    class={classes}
    {disabled}
    {closeOnSelect}
    {textValue}
    {title}
    data-testid={testId}
    aria-keyshortcuts={keyshortcuts}
    onSelect={() => onselect()}
  >
    {@render body()}
  </DropdownMenu.Item>
{:else}
  <DropdownMenu.CheckboxItem
    class={classes}
    {checked}
    {disabled}
    {closeOnSelect}
    {textValue}
    aria-keyshortcuts={keyshortcuts}
    onCheckedChange={() => onselect()}
  >
    {@render body()}
  </DropdownMenu.CheckboxItem>
{/if}
