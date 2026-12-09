<script lang="ts">
  import { DropdownMenu } from "bits-ui";
  import type { Snippet } from "svelte";

  interface Props {
    value: string;
    onchange: (value: string) => void;
    ariaLabel?: string;
    children: Snippet;
  }

  let { value, onchange, ariaLabel, children }: Props = $props();
</script>

<DropdownMenu.RadioGroup {value} onValueChange={(next) => onchange(next)} aria-label={ariaLabel}>
  {@render children()}
</DropdownMenu.RadioGroup>
