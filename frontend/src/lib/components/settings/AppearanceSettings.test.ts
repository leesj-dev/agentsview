import { cleanup, fireEvent, render, waitFor, within } from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vite-plus/test";

import AppearanceSettings from "./AppearanceSettings.svelte";
import { SettingsService } from "../../api/generated/index";
import { settings } from "../../stores/settings.svelte.js";
import { sync } from "../../stores/sync.svelte.js";
import { ui } from "../../stores/ui.svelte.js";

vi.mock("../../api/generated/index", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../../api/generated/index")>();
  return {
    ...orig,
    SettingsService: {
      putApiV1Settings: vi.fn(),
    },
  };
});

const settingsService = SettingsService as unknown as {
  putApiV1Settings: ReturnType<typeof vi.fn>;
};
const originalIsDesktop = sync.isDesktop;
const originalMatchMedia = window.matchMedia.bind(window);

describe("AppearanceSettings", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    settingsService.putApiV1Settings.mockResolvedValue({
      agent_dirs: {},
      chart_palette: "agentsview",
      github_configured: false,
      host: "127.0.0.1",
      port: 8080,
      read_only: false,
      require_auth: false,
      terminal: { mode: "auto" },
    });
    settings.chartPalette = "agentsview";
    settings.readOnly = false;
    settings.loaded = true;
    settings.saving = false;
    Object.defineProperty(sync, "isDesktop", {
      value: false,
      writable: true,
      configurable: true,
    });
  });

  afterEach(() => {
    ui.setZoomLevel(100);
    ui.renderUnknownXmlBlocksAsPreformatted = false;
    ui.alwaysShowYear = false;
    if (ui.highContrast) ui.toggleHighContrast();
    settings.chartPalette = "agentsview";
    settings.readOnly = false;
    settings.loaded = false;
    Object.defineProperty(sync, "isDesktop", {
      value: originalIsDesktop,
      writable: true,
      configurable: true,
    });
    cleanup();
  });

  it("returns a pinned theme to following the device appearance", async () => {
    // A controllable prefers-color-scheme query, starting dark.
    const listeners = new Set<(e: MediaQueryListEvent) => void>();
    const query = {
      matches: true,
      media: "(prefers-color-scheme: dark)",
      addEventListener: (_: string, fn: (e: MediaQueryListEvent) => void) => listeners.add(fn),
      removeEventListener: (_: string, fn: (e: MediaQueryListEvent) => void) =>
        listeners.delete(fn),
    };
    const matchMedia = vi
      .spyOn(window, "matchMedia")
      .mockImplementation((q) =>
        q === query.media ? (query as unknown as MediaQueryList) : originalMatchMedia(q),
      );
    const root = document.documentElement;
    try {
      ui.theme = "light";
      const { getByRole } = render(AppearanceSettings);
      const group = getByRole("radiogroup", { name: "Theme" });
      expect(root.classList.contains("dark")).toBe(false);

      await fireEvent.click(within(group).getByRole("radio", { name: "Match device" }));
      expect(localStorage.getItem("theme")).toBe("system");
      expect(root.classList.contains("dark")).toBe(true);

      // The OS switches to light; the page follows without a reload.
      query.matches = false;
      for (const fn of listeners) fn({ matches: false } as MediaQueryListEvent);
      expect(root.classList.contains("dark")).toBe(false);

      await fireEvent.click(within(group).getByRole("radio", { name: "Dark" }));
      expect(localStorage.getItem("theme")).toBe("dark");
      expect(listeners.size).toBe(0);
      expect(root.classList.contains("dark")).toBe(true);
    } finally {
      ui.theme = "light";
      matchMedia.mockRestore();
    }
  });

  it.each([false, true])("shares one Zoom selector with desktop=%s", async (isDesktop) => {
    Object.defineProperty(sync, "isDesktop", {
      value: isDesktop,
      writable: true,
      configurable: true,
    });
    ui.setZoomLevel(120);
    const { getByTitle, getByRole, getAllByRole, queryByText } = render(AppearanceSettings);
    expect(getByTitle("Zoom").textContent).toContain("120%");
    expect(getByRole("combobox", { name: "Zoom" }).textContent).toContain("120%");
    expect(queryByText("Text size")).toBeNull();
    expect(queryByText("Desktop zoom")).toBeNull();
    await fireEvent.click(getByTitle("Zoom"));
    expect(getAllByRole("option").map((option) => option.textContent?.trim())).toEqual([
      "67%",
      "75%",
      "80%",
      "90%",
      "100%",
      "110%",
      "120%",
      "125%",
      "130%",
      "150%",
      "175%",
      "200%",
    ]);
    expect(getByRole("option", { name: "120%" }).getAttribute("aria-selected")).toBe("true");
    await fireEvent.pointerUp(getByRole("option", { name: "150%" }));
    await waitFor(() => expect(getByTitle("Zoom").textContent).toContain("150%"));
    expect(ui.zoomLevel).toBe(150);
    expect(localStorage.getItem("agentsview-zoom-level")).toBe("150");
    ui.zoomOut();
    await waitFor(() => expect(getByTitle("Zoom").textContent).toContain("130%"));
    ui.resetZoom();
    await waitFor(() => expect(getByTitle("Zoom").textContent).toContain("100%"));
  });

  it("keeps local Zoom available when server settings are read-only", async () => {
    settings.readOnly = true;
    const { getByRole, getByTitle } = render(AppearanceSettings);

    expect((getByRole("combobox", { name: "Zoom" }) as HTMLButtonElement).disabled).toBe(false);
    await fireEvent.click(getByTitle("Zoom"));
    await fireEvent.pointerUp(getByRole("option", { name: "120%" }));
    await waitFor(() => expect(getByTitle("Zoom").textContent).toContain("120%"));
    expect(ui.zoomLevel).toBe(120);
    expect(settingsService.putApiV1Settings).not.toHaveBeenCalled();
  });

  it("keeps Zoom local while another setting saves", async () => {
    const paletteResponse = {
      agent_dirs: {},
      chart_palette: "matplotlib" as const,
      github_configured: false,
      host: "127.0.0.1",
      port: 8080,
      read_only: false,
      require_auth: false,
      terminal: { mode: "auto" as const },
    };
    let finishPalette!: (value: typeof paletteResponse) => void;
    settingsService.putApiV1Settings.mockReturnValueOnce(
      new Promise((resolve) => {
        finishPalette = resolve;
      }),
    );

    const paletteSave = settings.save({ chart_palette: "matplotlib" });
    const { getByRole, getByTitle } = render(AppearanceSettings);
    await fireEvent.click(getByTitle("Zoom"));
    await fireEvent.pointerUp(getByRole("option", { name: "120%" }));

    await waitFor(() => expect(getByTitle("Zoom").textContent).toContain("120%"));
    expect(ui.zoomLevel).toBe(120);
    expect(settingsService.putApiV1Settings).toHaveBeenCalledTimes(1);

    finishPalette(paletteResponse);
    await paletteSave;
    expect(settingsService.putApiV1Settings).toHaveBeenCalledTimes(1);
    expect(localStorage.getItem("agentsview-zoom-level")).toBe("120");
    await waitFor(() => expect(settings.saving).toBe(false));
  });

  it("toggles the year display", async () => {
    const { getByRole } = render(AppearanceSettings);
    const toggle = getByRole("switch", { name: "Always show year" });
    expect((toggle as HTMLInputElement).checked).toBe(false);
    await fireEvent.click(toggle);
    expect(ui.alwaysShowYear).toBe(true);
    expect((toggle as HTMLInputElement).checked).toBe(true);
  });

  it("toggles rendering unknown XML blocks as preformatted text", async () => {
    const { getByRole } = render(AppearanceSettings);
    const checkbox = getByRole("switch", {
      name: "Render unknown XML blocks as preformatted text",
    });

    expect((checkbox as HTMLInputElement).checked).toBe(false);
    await fireEvent.click(checkbox);
    expect(ui.renderUnknownXmlBlocksAsPreformatted).toBe(true);
    expect((checkbox as HTMLInputElement).checked).toBe(true);
  });

  it("toggles high contrast", async () => {
    const { getByRole } = render(AppearanceSettings);
    expect(ui.highContrast).toBe(false);
    const toggle = getByRole("switch", { name: "High contrast" });
    expect((toggle as HTMLInputElement).checked).toBe(false);
    await fireEvent.click(toggle);
    expect(ui.highContrast).toBe(true);
    expect((toggle as HTMLInputElement).checked).toBe(true);
  });

  it("saves and confirms the selected chart palette", async () => {
    settingsService.putApiV1Settings.mockResolvedValue({
      agent_dirs: {},
      chart_palette: "matplotlib",
      github_configured: false,
      host: "127.0.0.1",
      port: 8080,
      read_only: false,
      require_auth: false,
      terminal: { mode: "auto" },
    });
    const { getByRole } = render(AppearanceSettings);

    await fireEvent.click(getByRole("radio", { name: "Matplotlib" }));

    expect(settingsService.putApiV1Settings).toHaveBeenCalledWith({
      chart_palette: "matplotlib",
    });
    expect(getByRole("radio", { name: "Matplotlib" }).getAttribute("aria-checked")).toBe("true");
  });

  it("saves the chart palette when the server is read-only", async () => {
    settings.readOnly = true;
    settingsService.putApiV1Settings.mockResolvedValue({
      agent_dirs: {},
      chart_palette: "matplotlib",
      github_configured: false,
      host: "127.0.0.1",
      port: 8080,
      read_only: true,
      require_auth: false,
      terminal: { mode: "auto" },
    });
    const { getByRole } = render(AppearanceSettings);

    await fireEvent.click(getByRole("radio", { name: "Matplotlib" }));

    expect(settingsService.putApiV1Settings).toHaveBeenCalledWith({
      chart_palette: "matplotlib",
    });
    await waitFor(() =>
      expect(getByRole("radio", { name: "Matplotlib" }).getAttribute("aria-checked")).toBe("true"),
    );
  });
});
