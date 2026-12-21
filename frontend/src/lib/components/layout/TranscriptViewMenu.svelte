<script lang="ts">
  import Menu from "../ui/Menu.svelte";
  import MenuContent from "../ui/MenuContent.svelte";
  import MenuItem from "../ui/MenuItem.svelte";
  import MenuRadioGroup from "../ui/MenuRadioGroup.svelte";
  import MenuRadioItem from "../ui/MenuRadioItem.svelte";
  import MenuSeparator from "../ui/MenuSeparator.svelte";
  import MenuTrigger from "../ui/MenuTrigger.svelte";
  import { m } from "../../i18n/index.js";
  import { CheckIcon, ChevronDownIcon, LayoutListIcon } from "../../icons.js";
  import {
    ALL_BLOCK_TYPES,
    ui,
    type BlockType,
    type MessageLayout,
    type ReadingWidth,
    type TranscriptMode,
  } from "../../stores/ui.svelte.js";

  // One labeled control for "how much of the transcript do I see": the
  // message layout, the transcript mode, and block visibility. It replaces
  // the unlabeled layout-cycle icon, the Normal/Focused toggle, and the
  // block filter funnel.
  const LAYOUTS: { id: MessageLayout; name: () => string; description: () => string }[] = [
    { id: "default", name: m.appearance_layout_default, description: m.header_view_layout_default_description },
    { id: "compact", name: m.appearance_layout_compact, description: m.header_view_layout_compact_description },
    { id: "stream", name: m.appearance_layout_stream, description: m.header_view_layout_stream_description },
    { id: "skim", name: m.appearance_layout_skim, description: m.header_view_layout_skim_description },
  ];

  const MODES: { id: TranscriptMode; name: () => string }[] = [
    { id: "normal", name: m.header_view_mode_normal },
    { id: "focused", name: m.header_view_mode_focused },
  ];

  const WIDTHS: { id: ReadingWidth; name: () => string }[] = [
    { id: "default", name: m.appearance_reading_width_default },
    { id: "wider", name: m.appearance_reading_width_wider },
    { id: "full", name: m.appearance_reading_width_full },
  ];

  const BLOCK_LABELS: Record<BlockType, () => string> = {
    user: m.header_transcript_blocks_user,
    assistant: m.header_transcript_blocks_assistant,
    thinking: m.header_transcript_blocks_thinking,
    tool: m.header_transcript_blocks_tool,
    code: m.header_transcript_blocks_code,
    system: m.header_transcript_blocks_system,
    hook: m.header_transcript_blocks_hook,
  };

  const layoutName = $derived(
    (LAYOUTS.find((layout) => layout.id === ui.messageLayout) ?? LAYOUTS[0]!).name(),
  );
  const filtered = $derived(ui.hasBlockFilters);
  const focused = $derived(ui.transcriptMode === "focused");
  // The default layout is left unnamed so the trigger does not read as
  // "every view setting is at its default": Reading width also starts at
  // Default, and the trigger does not show it.
  const labelFor = (layout: MessageLayout, name: string, inFocus: boolean) => {
    if (layout === "default") return inFocus ? m.header_view_trigger_focused_default_layout() : "";
    return inFocus ? m.header_view_trigger_focused({ layout: name }) : m.header_view_trigger({ layout: name });
  };
  // The prefix names the control in muted ink; the value carries the weight.
  const triggerValue = $derived(labelFor(ui.messageLayout, layoutName, focused));
  const triggerText = $derived(
    triggerValue ? `${m.header_view_prefix()} ${triggerValue}` : m.header_view_prefix(),
  );
</script>

<!-- A schematic of each layout, drawn as vectors so it stays sharp at any
     display scale. Each one shows what sets the layout apart: Default puts
     the prompt in a bubble on the right with open prose and branched tool
     rows below, Compact packs the same tighter, Stream runs the prompt as a
     full-width band over one column of prose, and Skim reduces every
     message and tool call to one line. -->
{#snippet preview(layout: MessageLayout)}
  <svg class="preview" viewBox="0 0 48 32" aria-hidden="true">
    {#if layout === "default"}
      <rect class="bubble" x="22" y="3" width="23" height="6" rx="3" />
      <rect class="text" x="3" y="13" width="38" height="1.6" />
      <rect class="text" x="3" y="16.5" width="30" height="1.6" />
      <path class="branch" d="M4.5 21v5.5a1.5 1.5 0 0 0 1.5 1.5h2M4.5 22.5a1.5 1.5 0 0 0 1.5 1.5h2" />
      <rect class="row" x="10" y="23.3" width="14" height="1.4" />
      <rect class="row" x="10" y="27.3" width="18" height="1.4" />
    {:else if layout === "compact"}
      <rect class="bubble" x="24" y="2" width="21" height="4.5" rx="2.25" />
      <rect class="text" x="3" y="9" width="38" height="1.2" />
      <rect class="text" x="3" y="11.6" width="32" height="1.2" />
      <rect class="row" x="6" y="14.5" width="16" height="1.2" />
      <rect class="bubble" x="28" y="18" width="17" height="4.5" rx="2.25" />
      <rect class="text" x="3" y="25" width="36" height="1.2" />
      <rect class="text" x="3" y="27.6" width="26" height="1.2" />
    {:else if layout === "stream"}
      <rect class="bubble" x="2" y="2" width="44" height="8" rx="1.5" />
      <rect class="text" x="5" y="5.2" width="30" height="1.6" />
      <rect class="text" x="5" y="13.5" width="38" height="1.6" />
      <rect class="text" x="5" y="17.5" width="32" height="1.6" />
      <rect class="row" x="7" y="21.5" width="18" height="1.4" />
      <rect class="text" x="5" y="25.5" width="36" height="1.6" />
    {:else}
      {#each [2.5, 6.5, 10.5, 14.5, 18.5, 22.5, 26.5] as y, index (y)}
        {@const tool = index % 3 === 1}
        {#if index === 0}<rect class="bubble" x="2" y={y - 0.5} width="44" height="3" />{/if}
        <rect class={tool ? "row" : "text"} x={tool ? 7 : 4} y={y + 0.8} width={[36, 22, 32, 38, 20, 34, 28][index]} height="1.4" />
      {/each}
    {/if}
  </svg>
{/snippet}

<Menu align="end">
  <MenuTrigger
    class={["view-trigger", { filtered }]}
    title={triggerText}
    ariaLabel={focused
      ? m.header_view_trigger_label_focused({ layout: layoutName })
      : m.header_view_trigger_label({ layout: layoutName })}
  >
    <!-- Hidden copies of the label for every layout in the current mode
         share one grid cell with the visible label, so the trigger is as
         wide as its widest label in the current language. Switching layouts
         does not move its neighbors. Focus mode's longer labels are left
         out: reserving them would cost the header about 200px all the time
         to keep a rarely toggled mode from shifting the controls. -->
    <span class="view-trigger-label-box">
      {#each LAYOUTS as layout (layout.id)}
        <span class="view-trigger-sizer" aria-hidden="true">{[m.header_view_prefix(), labelFor(layout.id, layout.name(), focused)].filter(Boolean).join(" ")}</span>
      {/each}
      <!-- The icon and chevron travel with the visible label, which
           sits at the end of the reserved width: the quiet space falls on
           the title side, and the label stays beside the follow and sort
           controls. -->
      <span class="view-trigger-current">
        <LayoutListIcon size="14" strokeWidth="1.75" aria-hidden="true" />
        <span class="view-trigger-text"><span class="view-trigger-prefix">{m.header_view_prefix()}</span>{#if triggerValue}{" "}<span class="view-trigger-value">{triggerValue}</span>{/if}</span>
        <ChevronDownIcon size="12" strokeWidth="2" aria-hidden="true" />
      </span>
    </span>
  </MenuTrigger>
  <MenuContent ariaLabel={m.header_view_menu_label()} class="view-menu">
    <div class="ui-menu__heading" role="presentation">{m.header_view_layout_heading()}</div>
    <MenuRadioGroup
      value={ui.messageLayout}
      onchange={(value) => ui.setLayout(value as MessageLayout)}
      ariaLabel={m.header_view_layout_heading()}
    >
      {#each LAYOUTS as layout (layout.id)}
        <MenuRadioItem value={layout.id} closeOnSelect={false} textValue={layout.name()} class="view-option">
          <!-- The schematic sits at the right edge, so layout names share one
               text column with the mode and block-visibility labels. -->
          <span class="option">
            <span class="option-text">
              <span class="option-name">{layout.name()}</span>
              <span class="option-description">{layout.description()}</span>
            </span>
            {@render preview(layout.id)}
          </span>
        </MenuRadioItem>
      {/each}
    </MenuRadioGroup>
    <MenuSeparator />
    <div class="ui-menu__heading" role="presentation">{m.appearance_reading_width()}</div>
    <MenuRadioGroup
      value={ui.readingWidth}
      onchange={(value) => ui.setReadingWidth(value as ReadingWidth)}
      ariaLabel={m.appearance_reading_width()}
    >
      {#each WIDTHS as width (width.id)}
        <MenuRadioItem value={width.id} textValue={width.name()} class="view-option">
          <span class="option-text">
            <span class="option-name">{width.name()}</span>
          </span>
        </MenuRadioItem>
      {/each}
    </MenuRadioGroup>
    <MenuSeparator />
    <div class="ui-menu__heading" role="presentation">{m.header_view_mode_heading()}</div>
    <MenuRadioGroup
      value={ui.transcriptMode}
      onchange={(value) => ui.setTranscriptMode(value as TranscriptMode)}
      ariaLabel={m.header_view_mode_heading()}
    >
      {#each MODES as mode (mode.id)}
        <MenuRadioItem value={mode.id} closeOnSelect={false} textValue={mode.name()} class="view-option">
          <span class="option-text">
            <span class="option-name">{mode.name()}</span>
          </span>
        </MenuRadioItem>
      {/each}
    </MenuRadioGroup>
    <MenuSeparator />
    <div class="ui-menu__heading" role="presentation">{m.header_transcript_visibility()}</div>
    {#each ALL_BLOCK_TYPES as block (block)}
      <MenuItem
        checked={ui.isBlockVisible(block)}
        closeOnSelect={false}
        onselect={() => ui.toggleBlock(block)}
        textValue={BLOCK_LABELS[block]()}
      >
        {#snippet icon()}
          {#if ui.isBlockVisible(block)}<CheckIcon size="12" strokeWidth="2.2" />{/if}
        {/snippet}
        {BLOCK_LABELS[block]()}
      </MenuItem>
    {/each}
    <MenuSeparator />
    <!-- Always mounted (disabled when nothing is hidden) so keyboard focus
         never lands on an item that disappears under it. -->
    <MenuItem
      closeOnSelect={false}
      disabled={!ui.hasBlockFilters}
      onselect={() => ui.showAllBlocks()}
    >
      {m.header_transcript_show_all()}
    </MenuItem>
  </MenuContent>
</Menu>

<style>
  :global(.view-trigger) {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 26px;
    padding: 0 9px;
    border: 1px solid var(--border-default);
    border-radius: var(--radius-sm);
    font-size: 12px;
    font-weight: 500;
    color: var(--text-primary);
    white-space: nowrap;
    flex-shrink: 1;
    min-width: 0;
    max-width: 100%;
    margin-right: 4px;
  }

  :global(.view-trigger:hover) {
    background: var(--bg-surface-hover);
  }

  /* A ghost control: no fill or frame on the button, whose width is
     reserved for the longest label, so it never reads as an empty field.
     Hover and the open menu draw a fill around the visible label instead.
     The selector outranks kit-ui's trigger rules. */
  :global(:root .ui-menu__trigger.view-trigger),
  :global(:root .ui-menu__trigger.view-trigger:hover),
  :global(:root .ui-menu__trigger.view-trigger[aria-expanded="true"]) {
    background: transparent;
    border-color: transparent;
    box-shadow: none;
  }

  :global(.ui-menu__trigger.view-trigger:not(:hover):not([aria-expanded="true"])) {
    color: var(--text-secondary);
  }

  .view-trigger-prefix {
    font-weight: 400;
    color: var(--text-muted);
  }

  .view-trigger-value {
    font-weight: 500;
    color: var(--text-primary);
  }

  /* Hug the visible label so the fill does not span the reserved width. */
  .view-trigger-current {
    justify-self: end;
    max-width: 100%;
    border-radius: var(--radius-sm);
    transition: background var(--transition-fast, 0.1s), box-shadow var(--transition-fast, 0.1s);
  }

  :global(.ui-menu__trigger.view-trigger:hover) .view-trigger-current,
  :global(.ui-menu__trigger.view-trigger[aria-expanded="true"]) .view-trigger-current {
    background: var(--bg-surface-hover);
    box-shadow:
      0 0 0 4px var(--bg-surface-hover),
      0 0 0 5px var(--border-default);
  }

  /* The chosen layout and content mode are marked by the check and a
     medium-weight name. Rows keep the plain item styling of the Resume and
     More menus, so a row fill only ever means hover or keyboard focus. */
  :global(.view-menu .ui-menu__radio-item[aria-checked="true"]) .option-name {
    font-weight: var(--selected-strong-weight);
  }

  :global(.view-trigger) {
    justify-content: flex-start;
  }

  /* Only a pane too narrow for the full label shrinks the trigger; the
     label then ends in an ellipsis, and the tooltip and accessible name
     still carry it in full. */
  .view-trigger-label-box {
    display: grid;
    flex: 1;
    min-width: 0;
  }

  .view-trigger-sizer,
  .view-trigger-current {
    grid-area: 1 / 1;
    min-width: 0;
  }

  .view-trigger-sizer,
  .view-trigger-text {
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    text-align: left;
  }

  /* Each sizer reserves the icon before the label (14px and a 6px gap)
     and the chevron after it: a 6px gap and the 12px chevron. */
  .view-trigger-sizer {
    visibility: hidden;
    padding-left: 20px;
    padding-right: 18px;
  }

  .view-trigger-current {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .view-trigger-current > :global(svg:last-child) {
    color: var(--text-muted);
  }

  /* On a mobile viewport the reserved label width would crowd the session
     title beside the trigger. There the trigger shows only its icon,
     filter dot, and chevron; the tooltip and accessible
     name still carry the label. Matches the 760px mobile layout query. */
  @media (max-width: 760px) {
    .view-trigger-sizer,
    .view-trigger-text,
    .view-filter-dot:not(.shown) {
      display: none;
    }

    /* The chevron sits by its icon, as on the Resume trigger. */
    .view-trigger-current {
      gap: var(--space-2);
    }
  }

  :global(.view-trigger) :global(svg) {
    flex-shrink: 0;
  }

  /* The block toggles' icon slot matches the radio items' 12px check
     slot, so all three sections share one indent. Every section marks its
     selection with the same check. */
  :global(.view-menu) {
    width: 300px;
    --menu-icon-width: 12px;
  }

  :global(.view-menu .ui-menu__radio-content) {
    flex: 1;
  }

  .option {
    display: flex;
    flex: 1;
    align-items: center;
    gap: var(--space-4);
    min-width: 0;
  }

  .option-text {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
    white-space: normal;
  }

  .option-name {
    font-size: 12.5px;
    color: var(--text-primary);
  }

  .option-description {
    font-size: 11.5px;
    line-height: 1.35;
    color: var(--text-muted);
  }

  .preview {
    width: 48px;
    height: 32px;
    flex-shrink: 0;
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-sm);
    background: var(--bg-primary);
  }

  .preview .bubble { fill: var(--text-primary); opacity: 0.1; }
  .preview .text { fill: var(--text-secondary); opacity: 0.55; }
  .preview .row { fill: var(--text-muted); opacity: 0.55; }
  .preview .branch { fill: none; stroke: var(--text-muted); stroke-width: 0.6; opacity: 0.7; }
</style>
