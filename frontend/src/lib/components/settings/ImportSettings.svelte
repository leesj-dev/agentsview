<!--
  Imports official data exports from the chat apps that have no local
  transcript files: one row per source, each with its own file choice,
  progress, and result, so several imports can run back to back without
  reopening a dialog.
-->
<script lang="ts">
  import Button from "../ui/Button.svelte";
  import AgentLogo from "../ui/AgentLogo.svelte";
  import { m } from "../../i18n/index.js";
  import { UploadIcon } from "../../icons.js";
  import { sync } from "../../stores/sync.svelte.js";
  import { importChatGPT, importClaudeAI, importGeminiApps, type ImportCallbacks } from "../../api/client.js";
  import type { ImporterImportStats as ImportStats } from "../../api/generated/index";

  type SourceId = "chatgpt" | "claude-ai" | "gemini-apps";

  interface Source {
    id: SourceId;
    label: string;
    hint: string;
    accept: string;
    multiple: boolean;
    run: (files: File[], cb: ImportCallbacks) => Promise<ImportStats>;
  }

  interface SourceState {
    files: File[];
    phase: "idle" | "importing" | "indexing" | "done" | "error";
    progress: ImportStats | null;
    result: ImportStats | null;
    error: string | null;
  }

  const sources: Source[] = [
    {
      id: "chatgpt",
      label: "ChatGPT",
      hint: m.settings_import_hint_chatgpt(),
      accept: ".zip",
      multiple: false,
      run: (files, cb) => importChatGPT(files[0]!, cb),
    },
    {
      id: "claude-ai",
      label: "Claude.ai",
      hint: m.settings_import_hint_claude(),
      accept: ".zip,.json",
      multiple: false,
      run: (files, cb) => importClaudeAI(files[0]!, cb),
    },
    {
      id: "gemini-apps",
      label: "Gemini",
      hint: m.settings_import_hint_gemini(),
      accept: ".zip",
      multiple: true,
      run: (files, cb) => importGeminiApps(files, cb),
    },
  ];

  const idle = (): SourceState => ({ files: [], phase: "idle", progress: null, result: null, error: null });
  let states = $state<Record<SourceId, SourceState>>({
    chatgpt: idle(),
    "claude-ai": idle(),
    "gemini-apps": idle(),
  });
  let inputs: Partial<Record<SourceId, HTMLInputElement>> = {};

  // One archive write at a time: the server serializes imports anyway,
  // and a second upload would only wait behind the first.
  const running = $derived(Object.values(states).some((s) => s.phase === "importing" || s.phase === "indexing"));
  const unavailable = $derived(sync.readOnly || sync.archiveOnly);

  function choose(id: SourceId, list: FileList | null) {
    states[id] = { ...idle(), files: list ? Array.from(list) : [] };
  }

  async function start(source: Source) {
    const state = states[source.id];
    if (running || unavailable || state.files.length === 0) return;
    state.phase = "importing";
    state.progress = null;
    state.result = null;
    state.error = null;
    try {
      state.result = await source.run(state.files, {
        onProgress: (stats) => (state.progress = stats),
        onIndexing: () => (state.phase = "indexing"),
      });
      state.phase = "done";
      state.files = [];
      const input = inputs[source.id];
      if (input) input.value = "";
    } catch (e) {
      state.phase = "error";
      state.error = e instanceof Error ? e.message : m.import_failed();
    }
  }

  function processed(stats: ImportStats | null): number {
    return stats ? stats.imported + stats.updated + stats.skipped : 0;
  }

  function fileSummary(files: File[]): string {
    if (files.length === 1) return files[0]!.name;
    return m.settings_import_files_selected({ count: files.length });
  }
</script>

{#if unavailable}
  <p class="import-unavailable">{m.settings_import_unavailable()}</p>
{/if}

<div class="import-sources">
  {#each sources as source (source.id)}
    {@const state = states[source.id]}
    {@const busy = state.phase === "importing" || state.phase === "indexing"}
    <section class="import-source" aria-labelledby={`import-${source.id}`}>
      <header class="source-head">
        <AgentLogo agent={source.id} label={source.label} size={16} />
        <h3 id={`import-${source.id}`}>{source.label}</h3>
      </header>
      <p class="source-hint">{source.hint}</p>

      <div class="source-actions">
        <input
          bind:this={inputs[source.id]}
          class="visually-hidden"
          type="file"
          accept={source.accept}
          multiple={source.multiple}
          disabled={busy || unavailable}
          aria-label={m.settings_import_choose_aria({ source: source.label })}
          onchange={(e) => choose(source.id, e.currentTarget.files)}
        />
        <Button
          surface="outline"
          disabled={busy || unavailable}
          onclick={() => inputs[source.id]?.click()}
        >
          {source.multiple ? m.settings_import_choose_files() : m.settings_import_choose_file()}
        </Button>
        <span class="file-name" class:empty={state.files.length === 0}>
          {state.files.length ? fileSummary(state.files) : m.settings_import_no_file()}
        </span>
        <Button
          tone="info"
          surface="solid"
          disabled={state.files.length === 0 || running || unavailable}
          onclick={() => start(source)}
        >
          <UploadIcon size="14" aria-hidden="true" />
          {m.import_import()}
        </Button>
      </div>

      <div class="source-status" role="status" aria-live="polite">
        {#if state.phase === "importing"}
          <p class="msg">
            {state.progress ? m.import_processing_progress({ count: processed(state.progress) }) : m.import_importing()}
          </p>
        {:else if state.phase === "indexing"}
          <p class="msg">{m.import_rebuilding_index()}</p>
        {:else if state.phase === "done" && state.result}
          <p class="msg success">
            {m.import_processed({ count: processed(state.result) })}:
            {state.result.imported} {m.import_new()} · {state.result.updated} {m.import_updated()} ·
            {state.result.skipped} {m.import_unchanged()}{#if state.result.errors} · {state.result.errors} {m.import_errors()}{/if}
          </p>
        {:else if state.phase === "error"}
          <p class="msg error">{state.error}</p>
        {/if}
      </div>
    </section>
  {/each}
</div>

<style>
  .import-unavailable {
    margin: 0 0 var(--space-6);
    font-size: 12px;
    color: var(--text-muted);
  }

  .import-sources {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
  }

  .import-source {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-6);
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-lg);
    background: var(--bg-surface);
  }

  .source-head {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .source-head h3 {
    margin: 0;
    font-size: 13px;
    font-weight: 600;
    color: var(--text-primary);
  }

  .source-hint {
    margin: 0;
    font-size: 12px;
    line-height: 1.5;
    color: var(--text-secondary);
  }

  /* The file name takes the free width between the two buttons and
     wraps under them on a narrow panel. */
  .source-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin-top: var(--space-2);
  }

  .file-name {
    flex: 1 1 160px;
    min-width: 0;
    overflow: hidden;
    font-size: 12px;
    color: var(--text-primary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .file-name.empty {
    color: var(--text-muted);
  }

  .source-status:empty {
    display: none;
  }

  .msg {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .msg.success {
    color: var(--accent-green);
  }

  .msg.error {
    color: var(--accent-red);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip: rect(0 0 0 0);
    white-space: nowrap;
  }
</style>
