<!--
  An agent's brand mark. Colored brands keep their colors and one-color
  brands draw in the text color; agents without a mark fall back to their
  name in the agent's ink, so the identity never disappears.
-->
<script lang="ts">
  import { HarnessIcon } from "@kenn-io/kit-ui";
  import { agentMark } from "../../utils/agent-logos.js";
  import { agentInk, agentLabel } from "../../utils/agents.js";

  interface Props {
    agent: string;
    label?: string | null;
    /** Mark size in px. */
    size?: number;
  }

  let { agent, label, size = 14 }: Props = $props();
  let mark = $derived(agentMark(agent));
  let name = $derived(agentLabel(agent, label));
</script>

{#if mark?.kind === "svg"}
  <span class="agent-logo" role="img" aria-label={name} style:--agent-logo-size={`${size}px`}>{@html mark.svg}</span>
{:else if mark?.kind === "harness"}
  <span class="agent-logo"><HarnessIcon harness={mark.harness} label={name} {size} /></span>
{:else}
  <span class="agent-logo agent-logo--text" style:--agent-ink={agentInk(agent)}>{name}</span>
{/if}

<style>
  .agent-logo {
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    color: var(--text-primary);
  }

  .agent-logo :global(svg) {
    display: block;
    width: var(--agent-logo-size, 100%);
    height: var(--agent-logo-size, 100%);
  }

  .agent-logo--text {
    font-size: 11px;
    font-weight: var(--font-weight-semibold);
    white-space: nowrap;
    color: color-mix(in srgb, var(--agent-ink, var(--text-muted)) 82%, var(--text-primary));
  }
</style>
