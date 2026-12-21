<script lang="ts">
  import { onDestroy } from "svelte";
  import { getServerUrl } from "../../api/runtime.js";
  import { CheckIcon, LinkIcon } from "../../icons.js";
  import { m } from "../../i18n/index.js";
  import { getBasePath, router } from "../../stores/router.svelte.js";
  import { sync } from "../../stores/sync.svelte.js";
  import { copyToClipboard } from "../../utils/clipboard.js";

  interface Props {
    sessionId: string;
    ordinal: number;
    class?: string;
  }

  let { sessionId, ordinal, class: className = "" }: Props = $props();
  let copied = $state(false);
  let resetTimer: ReturnType<typeof setTimeout> | undefined;

  let url = $derived.by(() => {
    const server = getServerUrl();
    const href = router.buildMessageHref(sessionId, ordinal);
    // A host app that embeds the page sets this only for the archive on this computer.
    const hostBase = (window as { __KIT_UI_HOST_APP_LINK_BASE__?: unknown }).__KIT_UI_HOST_APP_LINK_BASE__;
    return server
      ? server.replace(/\/+$/, "") + href.slice(getBasePath().length)
      : typeof hostBase === "string"
        ? hostBase + href.slice(getBasePath().length + 1)
        : sync.isDesktop
          ? `agentsview://sessions/${encodeURIComponent(sessionId)}?msg=${ordinal}`
          : window.location.origin + href;
  });

  async function handleCopy(event: MouseEvent): Promise<void> {
    event.stopPropagation();
    const ok = await copyToClipboard(url);
    if (!ok) return;
    copied = true;
    clearTimeout(resetTimer);
    resetTimer = setTimeout(() => {
      copied = false;
    }, 1500);
  }

  onDestroy(() => {
    clearTimeout(resetTimer);
  });
</script>

<button
  type="button"
  class={["message-link-btn", "kit-control-states", className]}
  aria-label={copied ? m.message_content_copied() : m.message_content_copy_link()}
  title={copied ? m.message_content_copied() : m.message_content_copy_link()}
  onclick={handleCopy}
>
  {#if copied}
    <CheckIcon size="14" strokeWidth="2.4" aria-hidden="true" />
  {:else}
    <LinkIcon size="14" strokeWidth="2" aria-hidden="true" />
  {/if}
</button>

<style>
  .message-link-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    padding: 0;
    border: none;
    border-radius: var(--radius-sm, 4px);
    background: transparent;
    box-shadow: var(--shadow-raised, none);
    color: var(--text-muted);
    cursor: pointer;
    opacity: 0;
    transition:
      opacity var(--transition-fast) var(--transition-ease, ease),
      background var(--transition-fast) var(--transition-ease, ease),
      color var(--transition-fast) var(--transition-ease, ease),
      box-shadow var(--transition-fast) var(--transition-ease, ease);
    flex-shrink: 0;
  }

  .message-link-btn:focus-visible {
    opacity: 1;
  }

  @media (hover: none) {
    .message-link-btn {
      opacity: 1;
    }
  }

  .message-link-btn:hover {
    background: var(--bg-surface-hover);
    color: var(--text-secondary);
  }

  .message-link-btn:active {
    transform: scale(0.92);
  }

  .message-link-btn:where(:active) {
    box-shadow: var(--shadow-sunken, none);
  }
</style>
