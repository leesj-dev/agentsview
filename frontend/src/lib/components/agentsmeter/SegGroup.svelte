<!--
  A pill group of toggle buttons: exactly one is pressed. Used for the period
  and the Tokens or Cost choice, where the mockup draws a raised pill under
  the pressed option.
-->
<script lang="ts" generics="T extends string">
  interface Props {
    label: string;
    options: { value: T; label: string }[];
    value: T;
    onselect: (value: T) => void;
  }

  let { label, options, value, onselect }: Props = $props();
</script>

<div class="seg" role="group" aria-label={label}>
  {#each options as option (option.value)}
    <button
      type="button"
      aria-pressed={option.value === value}
      onclick={() => onselect(option.value)}>{option.label}</button
    >
  {/each}
</div>

<style>
  .seg {
    display: flex;
    padding: 3px;
    border-radius: 999px;
    background: var(--am-inset);
  }

  button {
    position: relative;
    border: 0;
    cursor: pointer;
    min-height: 32px;
    padding: 0 11px;
    border-radius: 999px;
    font: inherit;
    font-size: 13px;
    font-weight: 500;
    background: transparent;
    color: var(--am-muted);
    -webkit-tap-highlight-color: transparent;
  }

  /* 32px visible, 44px to touch. */
  button::after {
    content: "";
    position: absolute;
    inset: -6px -2px;
  }

  button[aria-pressed="true"] {
    background: var(--am-seg-on);
    box-shadow: var(--am-seg-shadow);
    color: var(--am-ink);
  }

  @media (min-width: 1024px) {
    button {
      padding: 0 14px;
    }
  }
</style>
