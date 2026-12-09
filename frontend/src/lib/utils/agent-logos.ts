import { HARNESS_ICONS, isHarnessIconId, type HarnessIconId } from "@kenn-io/kit-ui";
import { agentLabel } from "./agents.js";
import { agentGlyph } from "./agent-glyph.js";
import { AGENT_MARKS } from "./agent-marks.js";

// kit-ui's HarnessIcon set lists the agent products each mark stands for by
// display name, so an agent finds its mark by its key, by its display name,
// or by the key before its variant suffix ("codex-cloud" reads as "codex").
const harnessByProduct = new Map<string, HarnessIconId>(
  HARNESS_ICONS.flatMap((info) =>
    info.agents.map((product) => [product.toLowerCase(), info.id] as const),
  ),
);
// ChatGPT is OpenAI's product with no harness entry of its own.
harnessByProduct.set("chatgpt", "openai");

function lookup(agent: string): HarnessIconId | undefined {
  if (isHarnessIconId(agent)) return agent;
  return harnessByProduct.get(agentLabel(agent).toLowerCase());
}

/** The kit-ui harness for an agent, or undefined when it has none. */
export function agentHarness(agent: string): HarnessIconId | undefined {
  const direct = lookup(agent) ?? agentGlyph(agent);
  if (direct) return direct;
  const base = agent.split("-")[0] ?? "";
  return base && base !== agent ? lookup(base) : undefined;
}

// Factory's agent is Droid, whose glyph the ported set names after it.
const MARK_BY_HARNESS: Partial<Record<HarnessIconId, string>> = { factory: "droid" };

export type AgentMark = { kind: "svg"; svg: string } | { kind: "harness"; harness: HarnessIconId };

/**
 * The mark an agent shows: a ported brand glyph when one exists for its
 * harness, else kit-ui's harness glyph, else undefined.
 */
export function agentMark(agent: string): AgentMark | undefined {
  const harness = agentHarness(agent);
  if (!harness) return undefined;
  const svg = AGENT_MARKS[MARK_BY_HARNESS[harness] ?? harness];
  return svg ? { kind: "svg", svg } : { kind: "harness", harness };
}
