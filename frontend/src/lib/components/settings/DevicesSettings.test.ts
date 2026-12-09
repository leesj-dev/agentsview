// @vitest-environment jsdom
import { cleanup, fireEvent, render, waitFor } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vite-plus/test";

import { SettingsService, SyncService, type DevicesResponse } from "../../api/generated/index.js";
import { initI18n } from "../../i18n/index.js";
import { sessions } from "../../stores/sessions.svelte.js";
import { sync } from "../../stores/sync.svelte.js";
import DevicesSettings from "./DevicesSettings.svelte";

const initialDevices: DevicesResponse = {
  read_only: false,
  local_editable: true,
  devices: [
    {
      id: "0123456789abcdef0123456789abcdef",
      label: "dev-macbook.local",
      is_local: true,
      hostname: "dev-macbook.local",
    },
    {
      id: "linux-box",
      label: "linux-box",
      is_local: false,
      remote_host: {
        host: "linux-box",
        transport: "ssh",
        has_token: false,
        destination: "dev@linux-box.example",
        interval: "15m",
      },
    },
  ],
};

beforeEach(() => {
  localStorage.clear();
  initI18n();
  sessions.machineLabels = {};
  vi.spyOn(sync, "loadStatus").mockResolvedValue();
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  localStorage.clear();
  sessions.machineLabels = {};
});

describe("DevicesSettings", () => {
  it("renames the local device and updates session machine labels", async () => {
    vi.spyOn(SettingsService, "getApiV1SettingsDevices").mockResolvedValue(initialDevices);
    const putLabel = vi
      .spyOn(SettingsService, "putApiV1SettingsDevicesByIdLabel")
      .mockResolvedValue({
        ...initialDevices,
        devices: [{ ...initialDevices.devices[0]!, label: "MacBook" }, initialDevices.devices[1]!],
      });

    const { getByLabelText, getByRole, findByText } = render(DevicesSettings);
    const input = (await waitFor(() => getByLabelText("Display name"))) as HTMLInputElement;
    expect(input.value).toBe("dev-macbook.local");

    await fireEvent.input(input, { target: { value: "MacBook" } });
    await fireEvent.click(getByRole("button", { name: "Save" }));

    await findByText("Saved");
    expect(putLabel).toHaveBeenCalledWith(
      { id: "0123456789abcdef0123456789abcdef" },
      { label: "MacBook" },
    );
    expect(sessions.machineLabels["0123456789abcdef0123456789abcdef"]).toBe("MacBook");
  });

  it("tests and adds an SSH remote host from the dialog", async () => {
    vi.spyOn(SettingsService, "getApiV1SettingsDevices").mockResolvedValue({
      ...initialDevices,
      devices: [initialDevices.devices[0]!],
    });
    const testRemote = vi
      .spyOn(SettingsService, "postApiV1SettingsRemoteHostsTest")
      .mockResolvedValue({ ok: true, agent_count: 3 });
    const createRemote = vi
      .spyOn(SettingsService, "postApiV1SettingsRemoteHosts")
      .mockResolvedValue({
        ...initialDevices,
        devices: [
          initialDevices.devices[0]!,
          {
            id: "devbox",
            label: "Work Linux",
            is_local: false,
            remote_host: {
              host: "devbox",
              transport: "ssh",
              has_token: false,
              destination: "user@devbox.example",
              interval: "10m",
            },
          },
        ],
      });

    const { getByRole, getByLabelText, findByText } = render(DevicesSettings);
    await findByText("No remote hosts configured");

    await fireEvent.click(getByRole("button", { name: "Add remote host" }));
    await fireEvent.input(getByLabelText("Host key"), { target: { value: "devbox" } });
    await fireEvent.input(getByLabelText("SSH destination"), {
      target: { value: "user@devbox.example" },
    });
    await fireEvent.input(getByLabelText("Sync interval"), { target: { value: "10m" } });

    await fireEvent.click(getByRole("button", { name: "Test" }));
    await findByText("Connected (agents detected: 3)");
    expect(testRemote).toHaveBeenCalledWith(
      expect.objectContaining({
        host: "devbox",
        transport: "ssh",
        destination: "user@devbox.example",
      }),
    );

    const saveButtons = document.querySelectorAll("button");
    const dialogSave = Array.from(saveButtons).find(
      (b) => b.closest(".ui-dialog") && b.textContent?.trim() === "Save",
    );
    expect(dialogSave).toBeTruthy();
    await fireEvent.click(dialogSave!);

    await findByText("Work Linux");
    expect(createRemote).toHaveBeenCalledOnce();
    expect(sessions.machineLabels["devbox"]).toBe("Work Linux");
  });

  it("triggers manual sync for a configured remote host", async () => {
    vi.spyOn(SettingsService, "getApiV1SettingsDevices").mockResolvedValue(initialDevices);
    const syncRemotes = vi.spyOn(SyncService, "postApiV1SyncRemotes").mockResolvedValue(
      new Response(JSON.stringify({}), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    );

    const { getByRole, findByText } = render(DevicesSettings);
    await findByText("dev@linux-box.example");

    await fireEvent.click(getByRole("button", { name: "Sync" }));
    await findByText("Synced");

    expect(syncRemotes).toHaveBeenCalledWith({
      hosts: [{ host: "linux-box" }],
      include_local: false,
      full: false,
    });
  });
});
