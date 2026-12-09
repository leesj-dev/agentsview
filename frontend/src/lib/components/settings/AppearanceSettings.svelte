<script lang="ts">
  import { Toggle, type ThemeMode } from "@kenn-io/kit-ui";
  import Select from "../ui/Select.svelte";
  import Checkbox from "../ui/Checkbox.svelte";
  import SegmentedControl from "../ui/SegmentedControl.svelte";
  import { m } from "../../i18n/index.js";
  import { settings } from "../../stores/settings.svelte.js";
  import {
    ui,
    ALL_BLOCK_TYPES,
    ZOOM_STEPS,
    type BlockType,
    type MessageLayout,
    type ReadingWidth,
  } from "../../stores/ui.svelte.js";
  import {
    isChartPalette,
    type ChartPalette,
  } from "../../utils/chartPalette.js";

  const THEME_OPTIONS: { value: ThemeMode; label: string }[] = $derived([
    { value: "system", label: m.appearance_match_device() },
    { value: "light", label: m.appearance_light() },
    { value: "dark", label: m.appearance_dark() },
  ]);

  const CHART_PALETTE_OPTIONS: { value: ChartPalette; label: string }[] =
    $derived([
      {
        value: "agentsview",
        label: m.appearance_chart_palette_agentsview(),
      },
      {
        value: "matplotlib",
        label: m.appearance_chart_palette_matplotlib(),
      },
      {
        value: "colorblind",
        label: m.appearance_chart_palette_colorblind(),
      },
    ]);

  const LAYOUT_OPTIONS: { value: MessageLayout; label: string }[] = $derived([
    { value: "default", label: m.appearance_layout_default() },
    { value: "compact", label: m.appearance_layout_compact() },
    { value: "stream", label: m.appearance_layout_stream() },
    { value: "skim", label: m.appearance_layout_skim() },
  ]);

  const READING_WIDTH_OPTIONS: { value: ReadingWidth; label: string }[] = $derived([
    { value: "default", label: m.appearance_reading_width_default() },
    { value: "wider", label: m.appearance_reading_width_wider() },
    { value: "full", label: m.appearance_reading_width_full() },
  ]);

  const BLOCK_LABELS: Record<BlockType, string> = $derived({
    user: m.header_transcript_blocks_user(),
    assistant: m.header_transcript_blocks_assistant(),
    thinking: m.header_transcript_blocks_thinking(),
    tool: m.header_transcript_blocks_tool(),
    code: m.header_transcript_blocks_code(),
    system: m.header_transcript_blocks_system(),
    hook: m.header_transcript_blocks_hook(),
  });

  const ZOOM_OPTIONS = $derived(
    ZOOM_STEPS.map((step) => ({
      value: String(step),
      label: `${step}%`,
    })),
  );
</script>

<div class="appearance-settings">
  <div class="setting-row option-row">
    <span class="setting-label">{m.appearance_theme()}</span>
    <SegmentedControl
      options={THEME_OPTIONS}
      value={ui.themeMode}
      ariaLabel={m.appearance_theme()}
      onchange={(value) => (ui.themeMode = value as ThemeMode)}
    />
  </div>

  <div class="setting-row">
    <span class="setting-label">{m.appearance_high_contrast()}</span>
    <Toggle
      checked={ui.highContrast}
      ariaLabel={m.appearance_high_contrast()}
      onchange={() => ui.toggleHighContrast()}
    >
      {ui.highContrast ? m.appearance_on() : m.appearance_off()}
    </Toggle>
  </div>

  <div class="setting-row option-row">
    <span class="setting-label">{m.appearance_chart_palette()}</span>
    <SegmentedControl
      options={CHART_PALETTE_OPTIONS}
      value={settings.chartPalette}
      ariaLabel={m.appearance_chart_palette()}
      disabled={settings.saving}
      onchange={(value) => {
        if (!isChartPalette(value)) return;
        void settings.save({ chart_palette: value });
      }}
    />
  </div>

  <div class="setting-row option-row">
    <span class="setting-label">{m.appearance_message_layout()}</span>
    <SegmentedControl
      options={LAYOUT_OPTIONS}
      value={ui.messageLayout}
      ariaLabel={m.appearance_message_layout()}
      onchange={(value) => ui.setLayout(value as MessageLayout)}
    />
  </div>

  <div class="setting-row option-row">
    <span class="setting-label">{m.appearance_reading_width()}</span>
    <SegmentedControl
      options={READING_WIDTH_OPTIONS}
      value={ui.readingWidth}
      ariaLabel={m.appearance_reading_width()}
      onchange={(value) => ui.setReadingWidth(value as ReadingWidth)}
    />
  </div>

  <div class="setting-row">
    <span class="setting-label">{m.appearance_always_show_year()}</span>
    <Toggle
      checked={ui.alwaysShowYear}
      onchange={() => ui.toggleAlwaysShowYear()}
      ariaLabel={m.appearance_always_show_year()}
    >
      {ui.alwaysShowYear ? m.appearance_on() : m.appearance_off()}
    </Toggle>
  </div>

  <div class="setting-row">
    <span class="setting-label">{m.appearance_zoom()}</span>
    <Select
      options={ZOOM_OPTIONS}
      value={String(ui.zoomLevel)}
      label={m.appearance_zoom()}
      onchange={(value) => ui.setZoomLevel(Number(value))}
    />
  </div>

  <!-- Every switch sits in the control column with its On/Off state, as
       High contrast does; the setting's name is the row label. -->
  <div class="setting-row">
    <span class="setting-label">{m.appearance_render_unknown_xml_blocks()}</span>
    <Toggle
      checked={ui.renderUnknownXmlBlocksAsPreformatted}
      onchange={() => ui.toggleUnknownXmlBlocksAsPreformatted()}
      ariaLabel={m.appearance_render_unknown_xml_blocks()}
    >
      {ui.renderUnknownXmlBlocksAsPreformatted ? m.appearance_on() : m.appearance_off()}
    </Toggle>
  </div>

  <div class="setting-row column">
    <span class="setting-label">{m.appearance_block_visibility()}</span>
    <div class="block-toggles">
      {#each ALL_BLOCK_TYPES as bt}
        <Checkbox
          checked={ui.isBlockVisible(bt)}
          onchange={() => ui.toggleBlock(bt)}
          label={BLOCK_LABELS[bt]}
        />
      {/each}
    </div>
  </div>
</div>

<style>
  .appearance-settings {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  /* One label column for every row, so controls start on a shared edge
     instead of floating at the far right. */
  .setting-row {
    display: grid;
    grid-template-columns: var(--setting-label-width) minmax(0, 1fr);
    align-items: center;
    justify-items: start;
    gap: 12px;
  }

  .appearance-settings {
    --setting-label-width: 222px;
  }

  .setting-row > :global(:only-child) {
    grid-column: 1 / -1;
  }

  .setting-row.column {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    padding-top: var(--space-4);
    border-top: 1px solid var(--border-muted);
  }

  .setting-row.column > .setting-label {
    font-size: 13px;
    font-weight: var(--font-weight-semibold);
    color: var(--text-primary);
  }

  .setting-label {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-secondary);
    white-space: nowrap;
  }

  /* Two columns, so each block type lines up under the one above. */
  .block-toggles {
    display: grid;
    grid-template-columns: repeat(2, max-content);
    gap: var(--space-4) var(--space-8);
  }

  @media (max-width: 640px) {
    .setting-row.option-row {
      grid-template-columns: minmax(0, 1fr);
      justify-items: stretch;
    }

    .option-row .setting-label {
      align-self: flex-start;
    }

    .option-row :global(.ui-segmented) {
      width: 100%;
    }

    .option-row :global(.ui-segmented__btn) {
      flex: 1;
      min-width: 0;
      padding-inline: 6px;
    }
  }
</style>
