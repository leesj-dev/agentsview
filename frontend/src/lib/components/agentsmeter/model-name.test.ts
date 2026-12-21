import { describe, expect, it } from "vite-plus/test";
import { modelColor, modelColorMeta, modelName } from "./model-name.js";

describe("modelName", () => {
  it.each([
    ["claude-opus-4-5-20251101", "Opus 4.5"],
    ["claude-opus-4-5", "Opus 4.5"],
    ["claude-sonnet-4-20250514", "Sonnet 4"],
    ["claude-3-5-haiku-20241022", "Haiku 3.5"],
    ["gpt-6.2-sol", "GPT-6.2 Sol"],
    ["gemini-4-hydrogen-preview", "Gemini 4 Hydrogen"],
    ["gemini-4-helium-preview", "Gemini 4 Helium"],
    ["gemini-helium", "Gemini Helium"],
    ["copilot/claude-haiku-4-5", "Haiku 4.5"],
    ["deepseek-v4-flash", "DeepSeek V4 Flash"],
    ["glm-5-flashx", "GLM-5 FlashX"],
    ["some-unknown-model", "some-unknown-model"],
  ])("names %s as %s", (id, name) => {
    expect(modelName(id)).toBe(name);
  });
});

describe("modelColor", () => {
  it.each([
    ["claude-opus-5-5", 0, "oklch(0.52 0.22 306)"],
    ["claude-sonnet-5-5", 0, "oklch(0.68 0.14 68)"],
    ["claude-haiku-5-5", 0, "oklch(0.76 0.18 126)"],
    ["gpt-6.2-sol", 1, "oklch(0.57 0.162 261)"],
    ["gpt-6.1-terra", 0, "oklch(0.73 0.15 103)"],
    ["gpt-6.3-astra", 0, "oklch(0.51 0.19 21)"],
    ["gpt-6-luna", 0, "oklch(0.76 0.18 154)"],
    ["gemini-4-hydrogen-preview", 0, "oklch(0.68 0.12 203)"],
    ["gemini-4-neon", 0, "oklch(0.43 0.24 274)"],
    ["gemini-4-carbon", 0, "oklch(0.62 0.17 37)"],
    ["claude-fable-1", 0, "oklch(0.63 0.21 347)"],
  ])("colors %s at rank %i as %s", (id, rank, color) => {
    expect(modelColor(id, rank)).toBe(color);
  });

  it("spaces the newest 5 ranks in OKLCH and compresses older ranks", () => {
    expect(modelColor("gpt-6.3-sol", 0)).toBe("oklch(0.49 0.18 261)");
    expect(modelColor("gpt-6.2-sol", 1)).toBe("oklch(0.57 0.162 261)");
    expect(modelColor("gpt-6.1-sol", 2)).toBe("oklch(0.65 0.144 261)");
    expect(modelColor("gpt-6-sol", 3)).toBe("oklch(0.73 0.126 261)");
    expect(modelColor("gpt-5.6", 4)).toBe("oklch(0.81 0.108 261)");
    expect(modelColor("gpt-5.5", 5)).toBe("oklch(0.825 0.063 261)");
    expect(modelColor("gpt-5.4", 6)).toBe("oklch(0.84 0.063 261)");
  });

  it("keeps dated snapshots the same color as their base model", () => {
    expect(modelColor("claude-opus-5-5-20260101")).toBe(modelColor("claude-opus-5-5"));
  });

  it("orders gemini helium above hydrogen within the gemini family", () => {
    const hydrogen = modelColorMeta("gemini-4-hydrogen");
    const helium = modelColorMeta("gemini-4-helium");
    expect(helium.family).toBe("gemini");
    expect(helium.version).toBeGreaterThan(hydrogen.version);
  });
});
