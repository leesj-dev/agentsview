import { describe, expect, it } from "vite-plus/test";
import { agentHarness, agentMark } from "./agent-logos.js";

describe("agentHarness", () => {
  it.each([
    ["claude", "claude"],
    ["cowork", "claude"],
    ["codex", "openai"],
    ["codex-cloud", "openai"],
    ["chatgpt", "openai"],
    ["vscode-copilot", "vscode"],
    ["antigravity-cli", "antigravity"],
    ["kilo-legacy", "kilo"],
    ["vibe", "mistral"],
  ])("finds the %s harness as %s", (agent, harness) => {
    expect(agentHarness(agent)).toBe(harness);
  });

  it("returns undefined for an agent with no mark", () => {
    expect(agentHarness("not-an-agent")).toBeUndefined();
  });
});

describe("agentMark", () => {
  it("prefers a ported brand glyph", () => {
    expect(agentMark("codex")?.kind).toBe("svg");
    expect(agentMark("factory")?.kind).toBe("svg");
    const claude = agentMark("claude");
    expect(claude?.kind === "svg" && claude.svg).toContain("#D97757");
  });

  it("falls back to the kit-ui harness glyph", () => {
    expect(agentMark("gemini")).toEqual({ kind: "harness", harness: "gemini" });
  });
});
