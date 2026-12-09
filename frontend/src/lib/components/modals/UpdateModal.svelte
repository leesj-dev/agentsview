<script lang="ts">
  import Button from "../ui/Button.svelte";
  import Dialog from "../ui/Dialog.svelte";
  import { m } from "../../i18n/index.js";
  import { ui } from "../../stores/ui.svelte.js";
  import { sync } from "../../stores/sync.svelte.js";

  function close() {
    ui.activeModal = null;
  }
</script>

<Dialog title={m.update_title()} closeLabel={m.update_close()} width="400px" onclose={close}>
  {#if sync.updateAvailable && sync.latestVersion}
    <p class="update-text">
      {m.update_available({ version: sync.latestVersion })}
    </p>
    <p class="update-current">
      {m.update_current({ version: sync.serverVersion?.version ?? m.update_unknown() })}
    </p>
    <p class="update-instructions">
      {m.update_instructions()}
    </p>
  {:else}
    <p class="update-text">
      {m.update_latest({ version: sync.serverVersion?.version ?? m.update_unknown() })}
    </p>
  {/if}
  {#snippet footer()}
    <Button
      label={m.update_close_btn()}
      tone="info"
      surface="solid"
      onclick={close}
    />
  {/snippet}
</Dialog>

<style>
  .update-text {
    font-size: 12px;
    color: var(--text-primary);
    line-height: 1.5;
  }

  .update-current {
    font-size: 12px;
    color: var(--text-secondary);
    line-height: 1.5;
    margin-top: 4px;
  }

  .update-instructions {
    font-size: 12px;
    color: var(--text-secondary);
    line-height: 1.5;
    margin-top: 8px;
  }
</style>
