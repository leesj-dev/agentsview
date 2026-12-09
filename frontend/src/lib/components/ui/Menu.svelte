<!--
  Dropdown menu root, built on Bits UI DropdownMenu, which owns focus,
  roving keyboard navigation, typeahead, dismissal, and positioning. Pair it
  with MenuTrigger and MenuContent; takes the kit-ui Menu props the app
  uses. With `anchor` and no trigger it is a context menu that opens at a
  viewport point and hands focus back to `returnFocus` when it closes.
-->
<script lang="ts">
  import { DropdownMenu } from "bits-ui";
  import type { Snippet } from "svelte";
  import { setMenuContext, type MenuAlign, type MenuAnchorPoint } from "./menu.js";

  interface Props {
    open?: boolean;
    align?: MenuAlign;
    anchor?: MenuAnchorPoint | undefined;
    returnFocus?: HTMLElement | undefined;
    onopenchange?: (open: boolean) => void;
    children: Snippet;
  }

  let {
    open = $bindable(false),
    align = "start",
    anchor = undefined,
    returnFocus = undefined,
    onopenchange,
    children,
  }: Props = $props();

  setMenuContext({
    get align() {
      return align;
    },
    get anchor() {
      return anchor;
    },
    get returnFocus() {
      return returnFocus;
    },
  });
</script>

<DropdownMenu.Root bind:open onOpenChange={(next) => onopenchange?.(next)}>
  {@render children()}
</DropdownMenu.Root>
