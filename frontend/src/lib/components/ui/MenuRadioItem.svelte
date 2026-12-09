<script lang="ts">
  import { DropdownMenu } from "bits-ui";
  import type { Snippet } from "svelte";
  import type { ClassValue } from "svelte/elements";
  import { CheckIcon } from "../../icons.js";

  interface Props {
    value: string;
    disabled?: boolean;
    closeOnSelect?: boolean;
    textValue?: string;
    class?: ClassValue;
    children: Snippet;
  }

  let { value, disabled = false, closeOnSelect = true, textValue, class: className = "", children: itemContent }: Props = $props();
</script>

<DropdownMenu.RadioItem
  class={["ui-menu__item", "ui-menu__radio-item", className]}
  {value}
  {disabled}
  {closeOnSelect}
  {textValue}
>
  {#snippet children({ checked })}
    <span class="ui-menu__indicator" aria-hidden="true">
      {#if checked}<CheckIcon size="12" strokeWidth="2.2" />{/if}
    </span>
    <span class="ui-menu__radio-content">{@render itemContent()}</span>
  {/snippet}
</DropdownMenu.RadioItem>
