<!--
  A checkbox with an optional label, built on Bits UI Checkbox, which owns
  the checkbox role, keyboard toggle, and checked state. Drawn as a 16px
  box with a 4px corner and an input-colored edge; checked fills with the
  primary ink and shows a check. Takes the kit-ui Checkbox props the app
  uses.
-->
<script lang="ts">
  import { Checkbox } from "bits-ui";
  import { CheckIcon } from "../../icons.js";

  interface Props {
    checked?: boolean;
    disabled?: boolean;
    /** Label text after the box. */
    label?: string;
    /** Accessible name when there is no visible label. */
    ariaLabel?: string;
    onchange?: (checked: boolean) => void;
    class?: string;
  }

  let {
    checked = $bindable(false),
    disabled = false,
    label = undefined,
    ariaLabel = undefined,
    onchange = undefined,
    class: className = "",
  }: Props = $props();
</script>

<!-- kit-ui-check-ignore: the app's checkbox is Bits UI Checkbox, which replaces kit-ui Checkbox by design. -->
<label class={["ui-checkbox", { "ui-checkbox--disabled": disabled }, className]}>
  <Checkbox.Root
    class="ui-checkbox__box"
    bind:checked
    {disabled}
    aria-label={ariaLabel}
    onCheckedChange={(next) => onchange?.(next)}
  >
    {#snippet children({ checked: isChecked })}
      {#if isChecked}
        <CheckIcon class="ui-checkbox__check" size="14" strokeWidth="2" aria-hidden="true" />
      {/if}
    {/snippet}
  </Checkbox.Root>
  {#if label !== undefined}
    <span class="ui-checkbox__label">{label}</span>
  {/if}
</label>

<style>
  /* The edge is the input border; the dark box takes a faint input wash. */
  :global(:root) {
    --ui-checkbox-edge: rgb(0 0 0 / 0.1); /* kit-ui-check-ignore: input edge token */
    --ui-checkbox-fill: transparent;
    --ui-checkbox-ring: rgb(163 163 163 / 0.5); /* kit-ui-check-ignore: focus ring token */
  }

  :global(:root.dark) {
    --ui-checkbox-edge: rgb(255 255 255 / 0.15); /* kit-ui-check-ignore: input edge token */
    --ui-checkbox-fill: rgb(255 255 255 / 0.045); /* kit-ui-check-ignore: input wash token */
    --ui-checkbox-ring: rgb(115 115 115 / 0.5); /* kit-ui-check-ignore: focus ring token */
  }

  .ui-checkbox {
    display: inline-flex;
    align-items: center;
    gap: var(--space-4);
    cursor: pointer;
  }

  .ui-checkbox--disabled {
    cursor: not-allowed;
    opacity: var(--opacity-disabled);
  }

  :global(.ui-checkbox__box) {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 16px;
    height: 16px;
    flex-shrink: 0;
    box-sizing: border-box;
    padding: 0;
    border: 1px solid var(--ui-checkbox-edge);
    border-radius: var(--ui-radius-inline);
    background: var(--ui-checkbox-fill);
    color: var(--ui-primary-foreground);
    box-shadow: 0 1px 2px rgb(0 0 0 / 0.05); /* kit-ui-check-ignore: extra-small control lift */
    cursor: inherit;
    outline: none;
    transition: box-shadow var(--ui-duration-fast) var(--ui-ease);
  }

  :global(.ui-checkbox__box[data-state="checked"]) {
    border-color: var(--ui-primary);
    background: var(--ui-primary);
  }

  :global(.ui-checkbox__box:focus-visible) {
    border-color: var(--text-muted);
    box-shadow: 0 0 0 3px var(--ui-checkbox-ring);
  }

  :global(.ui-checkbox__check) {
    flex-shrink: 0;
  }

  .ui-checkbox__label {
    font-size: var(--font-size-sm);
    color: var(--text-secondary);
    min-width: 0;
  }

  @media (prefers-reduced-motion: reduce) {
    :global(.ui-checkbox__box) {
      transition: none;
    }
  }
</style>
