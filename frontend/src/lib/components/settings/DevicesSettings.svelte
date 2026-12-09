<script lang="ts">
  import { Chip, EmptyState, TextInput } from "@kenn-io/kit-ui";
  import { onMount } from "svelte";
  import {
    SettingsService,
    SyncService,
    type DeviceEntry,
    type DevicesResponse,
    type RemoteHostSpec,
    type RemoteSyncResponse,
  } from "../../api/generated/index.js";
  import { generatedErrorMessage } from "../../api/runtime.js";
  import { m } from "../../i18n/index.js";
  import {
    MonitorIcon,
    PencilIcon,
    PlusIcon,
    RefreshCwIcon,
    TrashIcon,
  } from "../../icons.js";
  import { sessions } from "../../stores/sessions.svelte.js";
  import { sync } from "../../stores/sync.svelte.js";
  import { formatRelativeTime } from "../../utils/format.js";
  import LoadError from "../shared/LoadError.svelte";
  import LoadingState from "../shared/LoadingState.svelte";
  import StateNotice from "../shared/StateNotice.svelte";
  import Button from "../ui/Button.svelte";
  import Dialog from "../ui/Dialog.svelte";
  import SegmentedControl from "../ui/SegmentedControl.svelte";

  type Transport = "ssh" | "http";

  interface RemoteFormState {
    mode: "create" | "edit";
    host: string;
    label: string;
    transport: Transport;
    url: string;
    token: string;
    hasToken: boolean;
    destination: string;
    interval: string;
  }

  let devices: DeviceEntry[] = $state([]);
  let readOnly: boolean = $state(false);
  let localEditable: boolean = $state(false);
  let loading: boolean = $state(true);
  let loaded: boolean = $state(false);
  let loadError: string | null = $state(null);

  // Draft display names keyed by device ID.
  let labelDrafts: Record<string, string> = $state({});
  let savingLabelId: string | null = $state(null);
  let labelFeedback: Record<string, { tone: "success" | "error"; message: string }> = $state({});

  // Per-host sync / test state.
  let syncingHost: string | null = $state(null);
  let testingHost: string | null = $state(null);
  let hostFeedback: Record<string, { tone: "success" | "error"; message: string }> = $state({});

  // Add / edit remote host dialog.
  let form: RemoteFormState | null = $state(null);
  let formSaving: boolean = $state(false);
  let formTesting: boolean = $state(false);
  let formError: string | null = $state(null);
  let formTestResult: { tone: "success" | "error"; message: string } | null = $state(null);

  // Remove confirmation dialog.
  let confirmRemoveHost: string | null = $state(null);
  let removing: boolean = $state(false);

  const localDevice = $derived(devices.find((d) => d.is_local) ?? null);
  const remoteDevices = $derived(devices.filter((d) => !d.is_local && d.remote_host));
  const otherDevices = $derived(devices.filter((d) => !d.is_local && !d.remote_host));
  const editable = $derived(localEditable && !readOnly);

  const transportOptions = $derived([
    { value: "ssh", label: "SSH" },
    { value: "http", label: "HTTP" },
  ]);

  function applyDevices(res: DevicesResponse) {
    devices = res.devices ?? [];
    readOnly = res.read_only;
    localEditable = res.local_editable;
    const nextDrafts: Record<string, string> = {};
    const nextLabels: Record<string, string> = { ...sessions.machineLabels };
    for (const dev of devices) {
      nextDrafts[dev.id] = dev.label;
      if (dev.label && dev.label !== dev.id) {
        nextLabels[dev.id] = dev.label;
      } else {
        delete nextLabels[dev.id];
      }
    }
    labelDrafts = nextDrafts;
    sessions.machineLabels = nextLabels;
  }

  function formatError(e: unknown, fallback: string): string {
    return generatedErrorMessage(e) || (e instanceof Error ? e.message : fallback);
  }

  async function loadDevices() {
    loading = true;
    loadError = null;
    try {
      const res = await SettingsService.getApiV1SettingsDevices();
      applyDevices(res);
      loaded = true;
    } catch (e) {
      loadError = formatError(e, m.settings_save_failed());
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void loadDevices();
  });

  async function saveLabel(dev: DeviceEntry, overrideLabel?: string) {
    if (!editable || savingLabelId) return;
    const target = (overrideLabel ?? labelDrafts[dev.id] ?? "").trim();
    if (dev.is_local && !target) return;
    savingLabelId = dev.id;
    delete labelFeedback[dev.id];
    try {
      const res = await SettingsService.putApiV1SettingsDevicesByIdLabel(
        { id: dev.id },
        { label: target },
      );
      applyDevices(res);
      labelFeedback = {
        ...labelFeedback,
        [dev.id]: { tone: "success", message: m.settings_devices_saved() },
      };
    } catch (e) {
      labelFeedback = {
        ...labelFeedback,
        [dev.id]: { tone: "error", message: formatError(e, m.settings_save_failed()) },
      };
    } finally {
      savingLabelId = null;
    }
  }

  function openCreateDialog() {
    form = {
      mode: "create",
      host: "",
      label: "",
      transport: "ssh",
      url: "",
      token: "",
      hasToken: false,
      destination: "",
      interval: "",
    };
    formError = null;
    formTestResult = null;
  }

  function openEditDialog(dev: DeviceEntry) {
    const rh = dev.remote_host;
    if (!rh) return;
    form = {
      mode: "edit",
      host: rh.host,
      label: dev.label !== rh.host ? dev.label : "",
      transport: rh.transport === "ssh" ? "ssh" : "http",
      url: rh.url ?? "",
      token: "",
      hasToken: rh.has_token,
      destination: rh.destination ?? "",
      interval: rh.interval ?? "",
    };
    formError = null;
    formTestResult = null;
  }

  function closeFormDialog() {
    if (formSaving) return;
    form = null;
    formError = null;
    formTestResult = null;
  }

  function buildFormSpec(f: RemoteFormState): RemoteHostSpec {
    const spec: RemoteHostSpec = {
      host: f.host.trim(),
      label: f.label.trim(),
      transport: f.transport,
      interval: f.interval.trim(),
    };
    if (f.transport === "ssh") {
      spec.destination = f.destination.trim();
    } else {
      spec.url = f.url.trim();
      if (f.token.trim() !== "") {
        spec.token = f.token.trim();
      }
    }
    return spec;
  }

  async function handleTestForm() {
    if (!form || formTesting) return;
    formTesting = true;
    formTestResult = null;
    formError = null;
    try {
      const res = await SettingsService.postApiV1SettingsRemoteHostsTest(buildFormSpec(form));
      if (res.ok) {
        formTestResult = {
          tone: "success",
          message: m.settings_devices_test_ok({ count: String(res.agent_count ?? 0) }),
        };
      } else {
        formTestResult = {
          tone: "error",
          message: res.error || m.settings_remote_connection_failed(),
        };
      }
    } catch (e) {
      formTestResult = {
        tone: "error",
        message: formatError(e, m.settings_remote_connection_failed()),
      };
    } finally {
      formTesting = false;
    }
  }

  async function handleSaveForm() {
    if (!form || formSaving) return;
    formSaving = true;
    formError = null;
    const spec = buildFormSpec(form);
    try {
      const res =
        form.mode === "create"
          ? await SettingsService.postApiV1SettingsRemoteHosts(spec)
          : await SettingsService.putApiV1SettingsRemoteByHostsHost({ host: form.host }, spec);
      applyDevices(res);
      form = null;
      void sync.loadStatus();
    } catch (e) {
      formError = formatError(e, m.settings_save_failed());
    } finally {
      formSaving = false;
    }
  }

  async function handleTestSavedHost(dev: DeviceEntry) {
    const rh = dev.remote_host;
    if (!rh || testingHost) return;
    testingHost = rh.host;
    delete hostFeedback[rh.host];
    try {
      const res = await SettingsService.postApiV1SettingsRemoteHostsTest({
        host: rh.host,
        transport: rh.transport,
        url: rh.url,
        destination: rh.destination,
      });
      hostFeedback = {
        ...hostFeedback,
        [rh.host]: res.ok
          ? {
              tone: "success",
              message: m.settings_devices_test_ok({ count: String(res.agent_count ?? 0) }),
            }
          : { tone: "error", message: res.error || m.settings_remote_connection_failed() },
      };
    } catch (e) {
      hostFeedback = {
        ...hostFeedback,
        [rh.host]: {
          tone: "error",
          message: formatError(e, m.settings_remote_connection_failed()),
        },
      };
    } finally {
      testingHost = null;
    }
  }

  async function handleSyncHost(host: string) {
    if (syncingHost) return;
    syncingHost = host;
    delete hostFeedback[host];
    try {
      const response = await SyncService.postApiV1SyncRemotes({
        hosts: [{ host }],
        include_local: false,
        full: false,
      });
      const payload = (await response.json()) as RemoteSyncResponse;
      const hostErr =
        payload.failures?.find((f) => f.host.host === host)?.error ?? payload.error ?? "";
      if (hostErr) {
        hostFeedback = { ...hostFeedback, [host]: { tone: "error", message: hostErr } };
      } else {
        hostFeedback = {
          ...hostFeedback,
          [host]: { tone: "success", message: m.settings_devices_synced() },
        };
      }
      await loadDevices();
      void sync.loadStatus();
    } catch (e) {
      hostFeedback = {
        ...hostFeedback,
        [host]: { tone: "error", message: formatError(e, m.settings_save_failed()) },
      };
    } finally {
      syncingHost = null;
    }
  }

  async function handleConfirmRemove() {
    if (!confirmRemoveHost || removing) return;
    removing = true;
    const host = confirmRemoveHost;
    try {
      const res = await SettingsService.deleteApiV1SettingsRemoteByHostsHost({ host });
      applyDevices(res);
      confirmRemoveHost = null;
      void sync.loadStatus();
    } catch (e) {
      hostFeedback = {
        ...hostFeedback,
        [host]: { tone: "error", message: formatError(e, m.settings_save_failed()) },
      };
      confirmRemoveHost = null;
    } finally {
      removing = false;
    }
  }
</script>

<div class="devices-settings">
  {#if loadError && !loaded}
    <LoadError message={loadError} onRetry={() => void loadDevices()} />
  {:else if loading && !loaded}
    <LoadingState label={m.settings_devices_loading()} />
  {:else}
    {#if loadError}
      <LoadError message={loadError} onRetry={() => void loadDevices()} />
    {/if}

    {#if !editable}
      <StateNotice description={m.settings_devices_read_only_note()} />
    {/if}

    {#if localDevice}
      <div class="subsection">
        <span class="subsection-title">{m.settings_devices_this_device()}</span>
        <div class="setting-row">
          <label class="setting-label" for="local-device-label">
            {m.settings_devices_display_name()}
          </label>
          <div class="control-stack">
            <div class="inline-field">
              <TextInput
                id="local-device-label"
                size="md"
                block
                disabled={!editable || savingLabelId === localDevice.id}
                placeholder={m.settings_devices_display_name_placeholder()}
                bind:value={labelDrafts[localDevice.id]}
                onkeydown={(e) => {
                  if (e.key === "Enter") void saveLabel(localDevice);
                }}
              />
              <Button
                tone="info"
                surface="solid"
                disabled={!editable ||
                  savingLabelId === localDevice.id ||
                  !(labelDrafts[localDevice.id] ?? "").trim() ||
                  (labelDrafts[localDevice.id] ?? "").trim() === localDevice.label}
                onclick={() => void saveLabel(localDevice)}
              >
                {savingLabelId === localDevice.id
                  ? m.settings_devices_saving()
                  : m.settings_devices_save()}
              </Button>
              {#if localDevice.hostname && localDevice.label !== localDevice.hostname}
                <Button
                  disabled={!editable || savingLabelId === localDevice.id}
                  onclick={() => void saveLabel(localDevice, localDevice.hostname)}
                >
                  {m.settings_devices_reset()}
                </Button>
              {/if}
            </div>
            <p class="meta-line">
              {localDevice.hostname
                ? m.settings_devices_local_meta({
                    hostname: localDevice.hostname,
                    id: localDevice.id,
                  })
                : m.settings_devices_local_meta_id_only({ id: localDevice.id })}
            </p>
            {#if labelFeedback[localDevice.id]}
              <p class="msg {labelFeedback[localDevice.id]!.tone}" role="status">
                {labelFeedback[localDevice.id]!.message}
              </p>
            {/if}
          </div>
        </div>
      </div>
      <div class="divider"></div>
    {/if}

    <div class="subsection">
      <div class="subsection-header">
        <span class="subsection-title">{m.settings_devices_remote_hosts()}</span>
        {#if editable}
          <Button onclick={openCreateDialog}>
            <PlusIcon size={13} />
            {m.settings_devices_add_remote()}
          </Button>
        {/if}
      </div>

      {#if remoteDevices.length === 0}
        <EmptyState
          title={m.settings_devices_remote_empty_title()}
          description={m.settings_devices_remote_empty_desc()}
        >
          {#snippet icon()}
            <MonitorIcon size={20} />
          {/snippet}
        </EmptyState>
      {:else}
        <div class="host-list">
          {#each remoteDevices as dev (dev.id)}
            {@const rh = dev.remote_host!}
            {@const feedback = hostFeedback[rh.host]}
            <div class="host-card">
              <div class="host-main">
                <div class="host-title-row">
                  <span class="host-label">{dev.label}</span>
                  <Chip size="sm">{rh.transport.toUpperCase()}</Chip>
                  {#if dev.label !== rh.host}
                    <code class="host-key">{rh.host}</code>
                  {/if}
                </div>
                <div class="host-meta">
                  <code class="host-target">
                    {rh.transport === "ssh" ? rh.destination || rh.host : rh.url}
                  </code>
                  <span class="dot">&middot;</span>
                  <span>
                    {rh.interval
                      ? m.settings_devices_every_interval({ interval: rh.interval })
                      : m.settings_devices_manual_only()}
                  </span>
                  <span class="dot">&middot;</span>
                  <span>
                    {dev.last_sync
                      ? m.settings_devices_last_sync({ time: formatRelativeTime(dev.last_sync) })
                      : m.settings_devices_never_synced()}
                  </span>
                </div>
                {#if dev.last_error}
                  <p class="msg error">{dev.last_error}</p>
                {/if}
                {#if feedback}
                  <p class="msg {feedback.tone}" role="status">{feedback.message}</p>
                {/if}
              </div>
              <div class="host-actions">
                <Button
                  disabled={!editable || syncingHost !== null}
                  onclick={() => void handleSyncHost(rh.host)}
                >
                  <RefreshCwIcon size={12} />
                  {syncingHost === rh.host
                    ? m.settings_devices_syncing()
                    : m.settings_devices_sync_now()}
                </Button>
                <Button
                  disabled={!editable || testingHost !== null}
                  onclick={() => void handleTestSavedHost(dev)}
                >
                  {testingHost === rh.host
                    ? m.settings_devices_testing()
                    : m.settings_devices_test()}
                </Button>
                <Button disabled={!editable} onclick={() => openEditDialog(dev)}>
                  <PencilIcon size={12} />
                  {m.settings_devices_edit()}
                </Button>
                <Button
                  tone="danger"
                  disabled={!editable}
                  onclick={() => (confirmRemoveHost = rh.host)}
                >
                  <TrashIcon size={12} />
                  {m.settings_devices_remove()}
                </Button>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </div>

    {#if otherDevices.length > 0}
      <div class="divider"></div>
      <div class="subsection">
        <span class="subsection-title">{m.settings_devices_other_devices()}</span>
        <div class="other-list">
          {#each otherDevices as dev (dev.id)}
            <div class="setting-row">
              <code class="setting-label mono-id" title={dev.id}>{dev.id}</code>
              <div class="control-stack">
                <div class="inline-field">
                  <TextInput
                    size="md"
                    block
                    disabled={!editable || savingLabelId === dev.id}
                    placeholder={dev.id}
                    bind:value={labelDrafts[dev.id]}
                    onkeydown={(e) => {
                      if (e.key === "Enter") void saveLabel(dev);
                    }}
                  />
                  <Button
                    disabled={!editable ||
                      savingLabelId === dev.id ||
                      (labelDrafts[dev.id] ?? "").trim() === dev.label}
                    onclick={() => void saveLabel(dev)}
                  >
                    {savingLabelId === dev.id
                      ? m.settings_devices_saving()
                      : m.settings_devices_save()}
                  </Button>
                  {#if dev.label !== dev.id}
                    <Button
                      disabled={!editable || savingLabelId === dev.id}
                      onclick={() => void saveLabel(dev, "")}
                    >
                      {m.settings_devices_reset()}
                    </Button>
                  {/if}
                </div>
                {#if labelFeedback[dev.id]}
                  <p class="msg {labelFeedback[dev.id]!.tone}" role="status">
                    {labelFeedback[dev.id]!.message}
                  </p>
                {/if}
              </div>
            </div>
          {/each}
        </div>
      </div>
    {/if}
  {/if}
</div>

{#if form}
  <Dialog
    title={form.mode === "create"
      ? m.settings_devices_add_remote()
      : m.settings_devices_edit_remote()}
    closeLabel={m.settings_devices_close()}
    onclose={closeFormDialog}
  >
    <div class="dialog-form">
      <div class="form-field">
        <span class="form-label">{m.settings_devices_field_transport()}</span>
        <SegmentedControl
          options={transportOptions}
          value={form.transport}
          ariaLabel={m.settings_devices_field_transport()}
          onchange={(v) => {
            if (form) {
              form.transport = v === "http" ? "http" : "ssh";
              formTestResult = null;
              formError = null;
            }
          }}
        />
      </div>

      <div class="form-field">
        <label class="form-label" for="rh-host">{m.settings_devices_field_host()}</label>
        <TextInput
          id="rh-host"
          size="md"
          block
          disabled={form.mode === "edit"}
          placeholder={m.settings_devices_field_host_placeholder()}
          bind:value={form.host}
        />
        <span class="form-hint">{m.settings_devices_field_host_hint()}</span>
      </div>

      <div class="form-field">
        <label class="form-label" for="rh-label">{m.settings_devices_field_label()}</label>
        <TextInput
          id="rh-label"
          size="md"
          block
          placeholder={m.settings_devices_field_label_placeholder()}
          bind:value={form.label}
        />
      </div>

      {#if form.transport === "ssh"}
        <div class="form-field">
          <label class="form-label" for="rh-destination">
            {m.settings_devices_field_destination()}
          </label>
          <TextInput
            id="rh-destination"
            size="md"
            block
            placeholder={m.settings_devices_field_destination_placeholder()}
            bind:value={form.destination}
          />
        </div>
      {:else}
        <div class="form-field">
          <label class="form-label" for="rh-url">{m.settings_devices_field_url()}</label>
          <TextInput
            id="rh-url"
            size="md"
            block
            type="url"
            placeholder={m.settings_devices_field_url_placeholder()}
            bind:value={form.url}
          />
        </div>
        <div class="form-field">
          <label class="form-label" for="rh-token">{m.settings_devices_field_token()}</label>
          <TextInput
            id="rh-token"
            size="md"
            block
            type="password"
            placeholder={form.mode === "edit" && form.hasToken
              ? m.settings_devices_field_token_keep_placeholder()
              : m.settings_devices_field_token_placeholder()}
            bind:value={form.token}
          />
        </div>
      {/if}

      <div class="form-field">
        <label class="form-label" for="rh-interval">{m.settings_devices_field_interval()}</label>
        <TextInput
          id="rh-interval"
          size="md"
          block
          placeholder={m.settings_devices_field_interval_placeholder()}
          bind:value={form.interval}
        />
        <span class="form-hint">{m.settings_devices_interval_restart_note()}</span>
      </div>

      {#if formTestResult}
        <p class="msg {formTestResult.tone}" role="status">{formTestResult.message}</p>
      {/if}
      {#if formError}
        <p class="msg error" role="alert">{formError}</p>
      {/if}
    </div>

    {#snippet footer()}
      <div class="dialog-footer">
        <Button
          disabled={formTesting || formSaving || !(form?.host.trim())}
          onclick={() => void handleTestForm()}
        >
          {formTesting ? m.settings_devices_testing() : m.settings_devices_test()}
        </Button>
        <div class="dialog-footer-right">
          <Button disabled={formSaving} onclick={closeFormDialog}>
            {m.settings_devices_cancel()}
          </Button>
          <Button
            tone="info"
            surface="solid"
            disabled={formSaving || !(form?.host.trim())}
            onclick={() => void handleSaveForm()}
          >
            {formSaving ? m.settings_devices_saving() : m.settings_devices_save()}
          </Button>
        </div>
      </div>
    {/snippet}
  </Dialog>
{/if}

{#if confirmRemoveHost}
  <Dialog
    title={m.settings_devices_remove_confirm_title()}
    tone="danger"
    closeLabel={m.settings_devices_close()}
    onclose={() => {
      if (!removing) confirmRemoveHost = null;
    }}
  >
    <p class="confirm-body">
      {m.settings_devices_remove_confirm_desc({ host: confirmRemoveHost })}
    </p>
    {#snippet footer()}
      <Button disabled={removing} onclick={() => (confirmRemoveHost = null)}>
        {m.settings_devices_cancel()}
      </Button>
      <Button
        tone="danger"
        surface="solid"
        disabled={removing}
        onclick={() => void handleConfirmRemove()}
      >
        {m.settings_devices_remove()}
      </Button>
    {/snippet}
  </Dialog>
{/if}

<style>
  .devices-settings {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
  }

  .subsection {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .subsection-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .subsection-title {
    font-size: 13px;
    font-weight: var(--font-weight-semibold);
    color: var(--text-primary);
  }

  .divider {
    border-top: 1px solid var(--border-muted);
    margin: 2px 0;
  }

  .control-stack {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    width: 100%;
    min-width: 0;
  }

  .inline-field {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    min-width: 0;
  }

  .inline-field :global(.kit-text-input) {
    flex: 1 1 auto;
    min-width: 0;
  }

  .meta-line,
  .form-hint {
    margin: 0;
    font-size: 11px;
    line-height: 1.4;
    color: var(--text-muted);
  }

  .mono-id {
    font-family: var(--font-mono, monospace);
    font-size: 11px;
    overflow-wrap: anywhere;
  }

  .host-list,
  .other-list {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .host-card {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: 12px 14px;
    background: var(--bg-surface);
    border: 1px solid var(--border-muted);
    border-radius: var(--radius-md);
  }

  .host-main {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }

  .host-title-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }

  .host-label {
    font-size: 13px;
    font-weight: var(--font-weight-semibold);
    color: var(--text-primary);
  }

  .host-key,
  .host-target {
    font-family: var(--font-mono, monospace);
    font-size: 11px;
    color: var(--text-secondary);
  }

  .host-meta {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .dot {
    color: var(--border-default);
  }

  .host-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .msg {
    margin: 0;
    font-size: 11px;
    line-height: 1.4;
  }

  .msg.success {
    color: var(--accent-green, #22c55e);
  }

  .msg.error {
    color: var(--accent-red, #ef4444);
  }

  .dialog-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .form-field {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .form-label {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-secondary);
  }

  .dialog-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    width: 100%;
  }

  .dialog-footer-right {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .confirm-body {
    margin: 0;
    font-size: 13px;
    line-height: 1.5;
    color: var(--text-secondary);
  }
</style>
