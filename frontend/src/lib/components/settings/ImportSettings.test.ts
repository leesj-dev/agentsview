// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vite-plus/test";
import { flushSync, mount, tick, unmount } from "svelte";
// @ts-ignore
import ImportSettings from "./ImportSettings.svelte";
import { importChatGPT, importGeminiApps } from "../../api/client.js";

vi.mock("../../api/client.js", () => ({
  importChatGPT: vi.fn(),
  importClaudeAI: vi.fn(),
  importGeminiApps: vi.fn(),
}));

const mockSync = vi.hoisted(() => ({ readOnly: false, archiveOnly: false }));
vi.mock("../../stores/sync.svelte.js", () => ({ sync: mockSync }));

const chatGPT = importChatGPT as unknown as ReturnType<typeof vi.fn>;
const gemini = importGeminiApps as unknown as ReturnType<typeof vi.fn>;

function section(label: string): HTMLElement {
  const heading = Array.from(document.querySelectorAll("h3")).find((h) => h.textContent === label)!;
  return heading.closest("section")!;
}

function pick(root: HTMLElement, files: File[]) {
  const input = root.querySelector<HTMLInputElement>("input[type=file]")!;
  Object.defineProperty(input, "files", { value: files, configurable: true });
  input.dispatchEvent(new Event("change", { bubbles: true }));
  flushSync();
}

function importButton(root: HTMLElement): HTMLButtonElement {
  return Array.from(root.querySelectorAll("button")).find(
    (b) => b.textContent?.trim() === "Import",
  )!;
}

describe("ImportSettings", () => {
  let component: ReturnType<typeof mount>;

  beforeEach(() => {
    mockSync.readOnly = false;
    mockSync.archiveOnly = false;
    chatGPT.mockReset();
    gemini.mockReset();
  });

  afterEach(() => {
    unmount(component);
    document.body.innerHTML = "";
  });

  it("sends every chosen Takeout part in one Gemini import", async () => {
    gemini.mockResolvedValue({ imported: 3, updated: 1, skipped: 2, errors: 0 });
    component = mount(ImportSettings, { target: document.body });
    const row = section("Gemini");
    expect(row.querySelector<HTMLInputElement>("input[type=file]")!.multiple).toBe(true);

    const parts = [new File(["a"], "takeout-001.zip"), new File(["b"], "takeout-002.zip")];
    pick(row, parts);
    expect(row.textContent).toContain("2 files selected");

    importButton(row).click();
    await tick();
    await tick();
    flushSync();

    expect(gemini).toHaveBeenCalledWith(parts, expect.any(Object));
    expect(row.textContent).toContain("3 new");
    expect(row.textContent).toContain("1 updated");
  });

  it("shows the server error on the row that failed", async () => {
    chatGPT.mockRejectedValue(new Error("ChatGPT import requires a .zip file"));
    component = mount(ImportSettings, { target: document.body });
    const row = section("ChatGPT");
    pick(row, [new File(["x"], "export.zip")]);

    importButton(row).click();
    await tick();
    await tick();
    flushSync();

    expect(row.textContent).toContain("ChatGPT import requires a .zip file");
    expect(section("Gemini").textContent).not.toContain("requires");
  });

  it("disables imports on a read-only archive", () => {
    mockSync.readOnly = true;
    component = mount(ImportSettings, { target: document.body });
    const row = section("Claude.ai");
    expect(importButton(row).disabled).toBe(true);
    expect(document.body.textContent).toContain("writable local archive");
  });
});
