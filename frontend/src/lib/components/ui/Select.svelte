<!--
  A single-choice dropdown for short fixed lists, built on Bits UI Select,
  which owns the listbox semantics, typeahead, and keyboard navigation.
  The trigger is an outlined field that shows the chosen label and a
  chevron; the list is a floating panel whose chosen row carries a check.
  Lists long enough to need search keep using kit-ui Typeahead.
-->
<script lang="ts" module>
  export interface SelectOption {
    value: string;
    label: string;
    disabled?: boolean;
  }
</script>

<script lang="ts">
  import { Select } from "bits-ui";
  import { CheckIcon, ChevronDownIcon } from "../../icons.js";

  interface Props {
    options: SelectOption[];
    value: string;
    onchange: (value: string) => void;
    /** Accessible name; also the trigger's tooltip. */
    label: string;
    placeholder?: string;
    disabled?: boolean;
    class?: string;
  }

  let {
    options,
    value,
    onchange,
    label,
    placeholder = "",
    disabled = false,
    class: className = "",
  }: Props = $props();

  const selectedLabel = $derived(options.find((option) => option.value === value)?.label);
</script>

<Select.Root
  type="single"
  {value}
  onValueChange={(next) => {
    if (next && next !== value) onchange(next);
  }}
  items={options}
  {disabled}
>
  <Select.Trigger class={["ui-select", className]} aria-label={label} title={label}>
    <span class="ui-select__value" class:ui-select__value--placeholder={!selectedLabel}>
      {selectedLabel ?? placeholder}
    </span>
    <ChevronDownIcon class="ui-select__chevron" size="16" aria-hidden="true" />
  </Select.Trigger>
  <Select.Portal>
    <Select.Content class="ui-select__content" align="start" sideOffset={4} collisionPadding={8}>
      <Select.Viewport class="ui-select__viewport">
        {#each options as option (option.value)}
          <Select.Item
            class="ui-select__item"
            value={option.value}
            label={option.label}
            disabled={option.disabled}
          >
            {#snippet children({ selected })}
              <span class="ui-select__item-label">{option.label}</span>
              {#if selected}
                <CheckIcon class="ui-select__check" size="14" aria-hidden="true" />
              {/if}
            {/snippet}
          </Select.Item>
        {/each}
      </Select.Viewport>
    </Select.Content>
  </Select.Portal>
</Select.Root>

<style>
  /* The trigger shares the checkbox's input edge and lift, so form fields
     read as one family. */
  :global(.ui-select) {
    display: inline-flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-4);
    box-sizing: border-box;
    min-width: 112px;
    height: var(--kit-control-height, 32px);
    padding: 0 var(--space-4) 0 var(--space-5);
    border: 1px solid var(--ui-checkbox-edge);
    border-radius: var(--ui-radius-control);
    background: var(--ui-checkbox-fill);
    box-shadow: 0 1px 2px rgb(0 0 0 / 0.05); /* kit-ui-check-ignore: extra-small control lift */
    font: inherit;
    font-size: var(--font-size-sm);
    color: var(--text-primary);
    white-space: nowrap;
    cursor: pointer;
    outline: none;
    transition:
      background var(--ui-duration-fast) var(--ui-ease),
      box-shadow var(--ui-duration-fast) var(--ui-ease);
  }

  :global(.ui-select:hover:not([data-disabled])) {
    background: var(--ui-hover);
  }

  :global(.ui-select:focus-visible) {
    border-color: var(--text-muted);
    box-shadow: 0 0 0 3px var(--ui-checkbox-ring);
  }

  :global(.ui-select[data-disabled]) {
    cursor: not-allowed;
    opacity: var(--opacity-disabled);
  }

  :global(.ui-select__value--placeholder) {
    color: var(--text-muted);
  }

  :global(.ui-select__chevron) {
    flex-shrink: 0;
    opacity: 0.5;
  }

  :global(.ui-select__content) {
    z-index: var(--z-popover);
    box-sizing: border-box;
    /* As wide as the trigger, so the open list reads as its extension. */
    width: var(--bits-select-anchor-width);
    max-height: min(384px, var(--bits-select-content-available-height, 384px));
    padding: var(--space-2);
    border: 1px solid var(--border-default);
    border-radius: var(--ui-radius-control);
    background: var(--bg-surface);
    box-shadow: var(--shadow-md);
    color: var(--text-primary);
    font-size: var(--font-size-sm);
    outline: none;
    overflow-y: auto;
    transform-origin: var(--bits-select-content-transform-origin);
    animation: ui-select-in var(--ui-duration-fast) var(--ui-ease);
  }

  :global(.ui-select__item) {
    position: relative;
    display: flex;
    align-items: center;
    min-height: 28px;
    padding: 0 32px 0 var(--space-4);
    border-radius: var(--ui-radius-inline);
    cursor: pointer;
    outline: none;
    user-select: none;
  }

  :global(.ui-select__item[data-highlighted]) {
    background: var(--ui-hover);
  }

  :global(.ui-select__item[data-disabled]) {
    cursor: not-allowed;
    opacity: var(--opacity-disabled);
  }

  :global(.ui-select__check) {
    position: absolute;
    right: var(--space-4);
  }

  @keyframes -global-ui-select-in {
    from {
      opacity: 0;
      transform: scale(0.96);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    :global(.ui-select),
    :global(.ui-select__content) {
      transition: none;
      animation: none;
    }
  }
</style>
