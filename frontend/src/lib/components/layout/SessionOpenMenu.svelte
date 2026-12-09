<script lang="ts">
  import {
    CheckIcon,
    ChevronDownIcon,
    CirclePlayIcon,
    CodeIcon,
    CopyIcon,
    FileTextIcon,
    FolderIcon,
    SquareTerminalIcon,
    TriangleAlertIcon,
  } from "../../icons.js";
  import type { Snippet } from "svelte";
  import { m } from "../../i18n/index.js";
  import Menu from "../ui/Menu.svelte";
  import MenuContent from "../ui/MenuContent.svelte";
  import MenuItem from "../ui/MenuItem.svelte";
  import MenuSeparator from "../ui/MenuSeparator.svelte";
  import MenuTrigger from "../ui/MenuTrigger.svelte";
  import type { SessionOpeners } from "./sessionOpeners.svelte.js";

  // The session header's Resume/Open trigger and its menu. Bits UI closes
  // the menu on Escape or an outside click; the header handles the
  // number-key shortcuts.
  interface Props {
    openers: SessionOpeners;
  }

  let { openers }: Props = $props();
</script>

{#snippet item(icon: Snippet | string, name: string, onselect?: () => void, href?: string, testId?: string)}
  <MenuItem class="open-menu-item" {onselect} {href} {testId} title={href ? name : undefined}>
    <span class="open-menu-num">
      {#if typeof icon === "string"}{icon}{:else}{@render icon()}{/if}
    </span>
    <span class="open-menu-name">{name}</span>
  </MenuItem>
{/snippet}

{#snippet terminalIcon()}<SquareTerminalIcon size="14" aria-hidden="true" />{/snippet}
{#snippet playIcon()}<CirclePlayIcon size="14" aria-hidden="true" />{/snippet}
{#snippet copyIcon()}<CopyIcon size="14" aria-hidden="true" />{/snippet}
{#snippet fileIcon()}<FileTextIcon size="14" aria-hidden="true" />{/snippet}
{#snippet codeIcon()}<CodeIcon size="14" aria-hidden="true" />{/snippet}
{#snippet folderIcon()}<FolderIcon size="14" aria-hidden="true" />{/snippet}

{#if openers.showDropdown}
  <span class="open-group">
    <Menu bind:open={openers.menuOpen} align="end">
      <MenuTrigger
        unstyled
        class={[
          "resume-btn",
          {
            "has-feedback-success": openers.feedback !== "" && openers.feedbackKind === "success",
            "has-feedback-error": openers.feedback !== "" && openers.feedbackKind === "error",
          },
        ]}
        title={openers.feedback ||
          (openers.canLaunch
            ? m.session_breadcrumb_resume_session_in_terminal()
            : m.session_breadcrumb_session_actions())}
        ariaLabel={openers.canLaunch
          ? m.session_breadcrumb_resume_session()
          : m.session_breadcrumb_session_actions()}
      >
        {#if openers.feedback}
          {#if openers.feedbackKind === "error"}
            <TriangleAlertIcon size="12" aria-hidden="true" />
          {:else}
            <CheckIcon size="12" aria-hidden="true" />
          {/if}
          <span class="resume-label">{openers.feedback}</span>
        {:else}
          <span class="resume-icon" aria-hidden="true">
            {#if openers.canLaunch}
              <SquareTerminalIcon size="12" />
            {:else}
              <FolderIcon size="12" />
            {/if}
          </span>
          <span class="resume-label">
            {openers.canLaunch
              ? m.session_breadcrumb_resume()
              : m.session_breadcrumb_open()}
          </span>
          <ChevronDownIcon size="10" aria-hidden="true" />
        {/if}
      </MenuTrigger>
      <MenuContent
        class="open-menu"
        ariaLabel={openers.canLaunch
          ? m.session_breadcrumb_resume_session()
          : m.session_breadcrumb_session_actions()}
      >
        {#if openers.canLaunch}
          {#each openers.terminalOpeners as opener, i (opener.id)}
            {@render item(String(i + 1), opener.name, () => openers.resumeIn(opener))}
          {/each}
          {@render item(terminalIcon, m.session_breadcrumb_default_terminal(), () => openers.resumeDefault())}
          {#if openers.codexLink}
            <MenuSeparator class="open-menu-divider" />
            {@render item(playIcon, m.session_breadcrumb_open_in_codex_desktop(), undefined, openers.codexLink, "codex-desktop-link")}
          {/if}
          {#if openers.claudeLink}
            <MenuSeparator class="open-menu-divider" />
            {@render item(playIcon, m.session_breadcrumb_open_in_claude_code(), undefined, openers.claudeLink, "claude-code-link")}
          {/if}
        {/if}
        {#if openers.canCopyCommand}
          {#if openers.canLaunch}<MenuSeparator class="open-menu-divider" />{/if}
          {@render item(copyIcon, m.session_breadcrumb_copy_command(), () => openers.copyResumeCommand())}
        {/if}
        {#if openers.isLocal}
          {@render item(fileIcon, m.session_breadcrumb_copy_directory_path(), () => openers.copyFilePath())}
          {#if openers.editorOpeners.length > 0 || openers.fileOpeners.length > 0}
            <MenuSeparator class="open-menu-divider" />
            <div class="ui-menu__heading" role="presentation">{m.session_breadcrumb_open_in()}</div>
            {#each openers.editorOpeners as opener (opener.id)}
              {@render item(codeIcon, opener.name, () => openers.openIn(opener))}
            {/each}
            {#each openers.fileOpeners as opener (opener.id)}
              {@render item(folderIcon, opener.name, () => openers.openIn(opener))}
            {/each}
          {/if}
        {/if}
        {#if openers.canLaunch && openers.claudeDesktopOpener}
          {@const claudeDesktop = openers.claudeDesktopOpener}
          <MenuSeparator class="open-menu-divider" />
          {@render item(playIcon, "Claude Desktop", () => openers.resumeIn(claudeDesktop))}
        {/if}
      </MenuContent>
    </Menu>
    <!-- Announces the outcome of a resume, open, or copy. Phones show it as
         a short-lived panel below the header, since their trigger is only
         an icon; wider screens show the same text in the trigger. -->
    <span
      class="open-feedback kit-sr-only"
      class:open-feedback--shown={openers.feedback !== ""}
      class:open-feedback--error={openers.feedbackKind === "error"}
      role="status"
    >{openers.feedback}</span>
  </span>
{/if}

<style>
  .open-group {
    position: relative;
    display: flex;
    align-items: center;
    flex-shrink: 0;
  }

  .open-group :global(.resume-btn) {
    display: flex;
    align-items: center;
    gap: 4px;
    font-size: 11px;
    font-weight: 500;
    color: var(--text-muted);
    padding: 1px 8px;
    border-radius: var(--radius-sm);
    background: var(--bg-tertiary);
    cursor: pointer;
    white-space: nowrap;
    flex-shrink: 0;
    transition: color 0.15s, background 0.15s;
  }

  .open-group :global(.resume-btn:hover),
  .open-group :global(.resume-btn[data-state="open"]) {
    color: var(--text-secondary);
    background: var(--bg-surface-hover);
  }

  .open-group :global(.resume-btn.has-feedback-success) {
    color: var(--accent-green, #2ea043);
  }

  .open-group :global(.resume-btn.has-feedback-error) {
    color: var(--accent-red, #e55);
  }

  .open-group :global(.resume-icon) {
    display: none;
  }

  /* On phones the trigger is an icon, so the header fits its title,
     metadata, and actions at 320px. Feedback shows as its status icon in
     the trigger and as a panel below the header, which takes no header
     width. The button's aria-label names it. */
  @media (max-width: 640px) {
    .open-group :global(.resume-btn) {
      padding: 1px 6px;
    }

    .open-group :global(.resume-icon) {
      display: flex;
    }

    .open-group :global(.resume-label) {
      display: none;
    }

    /* The header is the containing block here, so the menu (placed
       below) and the feedback panel line up with its right edge instead
       of the trigger, which sits too far left at 320px for a menu to open
       from it. */
    .open-group {
      position: static;
    }

    .open-feedback--shown {
      top: 100%;
      right: 6px;
      width: auto;
      height: auto;
      max-width: calc(100% - 12px);
      margin-top: 4px;
      padding: 4px 8px;
      overflow: visible;
      clip-path: none;
      white-space: normal;
      overflow-wrap: anywhere;
      font-size: 11px;
      color: var(--accent-green, #2ea043);
      background: var(--bg-popover);
      border: 1px solid var(--border-popover);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-lg);
      z-index: var(--z-popover);
      pointer-events: none;
    }

    .open-feedback--shown.open-feedback--error {
      color: var(--accent-red, #e55);
    }
  }

  :global(.open-menu) {
    min-width: 220px;
  }

  :global(.open-menu .open-menu-num) {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 18px;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
    color: var(--text-muted);
    flex-shrink: 0;
  }

  :global(.open-menu .ui-menu__label) {
    display: flex;
    align-items: center;
    gap: 8px;
  }
</style>
