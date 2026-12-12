import { describe, expect, it } from "vitest";
import { modelName } from "./model-name.js";

describe("modelName", () => {
  it.each([
    ["claude-opus-4-5-20251101", "Opus 4.5"],
    ["claude-opus-4-5", "Opus 4.5"],
    ["claude-sonnet-4-20250514", "Sonnet 4"],
    ["claude-3-5-haiku-20241022", "Haiku 3.5"],
    ["gpt-6.2-sol", "GPT-6.2 Sol"],
    ["gemini-4-hydrogen-preview", "Gemini 4 Hydrogen"],
    ["copilot/claude-haiku-4-5", "Haiku 4.5"],
    ["deepseek-v4-flash", "DeepSeek V4 Flash"],
    ["glm-5-flashx", "GLM-5 FlashX"],
    ["some-unknown-model", "some-unknown-model"],
  ])("names %s as %s", (id, name) => {
    expect(modelName(id)).toBe(name);
  });
});
