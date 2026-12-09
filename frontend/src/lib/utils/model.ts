import type { DbMessage as Message } from "../api/generated/index.js";

/**
 * Returns the model's group in aliases, or the name itself when it has none.
 * Only own keys count, so a reported name such as "constructor" never
 * resolves to an inherited object property.
 */
export function groupModelName(aliases: Record<string, string>, model: string): string {
  return Object.hasOwn(aliases, model) ? (aliases[model] ?? model) : model;
}

/**
 * Compute the most frequently used model across assistant messages.
 * Returns empty string if no model data is present.
 * Tie-break: alphabetically first model wins.
 * With aliases, messages count toward their model's group, and the result
 * is the group name.
 */
export function computeMainModel(
  messages: Message[],
  aliases: Record<string, string> = {},
): string {
  const counts = new Map<string, number>();
  for (const m of messages) {
    if (m.role === "assistant" && m.model && m.model !== "<synthetic>") {
      const model = groupModelName(aliases, m.model);
      counts.set(model, (counts.get(model) ?? 0) + 1);
    }
  }
  let best = "";
  let bestN = 0;
  for (const [model, n] of counts) {
    if (n > bestN || (n === bestN && model < best)) {
      best = model;
      bestN = n;
    }
  }
  return best;
}

export interface ModelEffort {
  model: string;
  reasoningEffort: string;
}

export function computeMainModelInfo(
  messages: Message[],
  aliases: Record<string, string> = {},
): ModelEffort {
  const model = computeMainModel(messages, aliases);
  if (!model) {
    return { model: "", reasoningEffort: "" };
  }

  const counts = new Map<string, number>();
  for (const message of messages) {
    if (
      message.role === "assistant" &&
      message.model &&
      groupModelName(aliases, message.model) === model
    ) {
      const effort = message.reasoning_effort ?? "";
      counts.set(effort, (counts.get(effort) ?? 0) + 1);
    }
  }

  let bestEffort = "";
  let bestN = 0;
  for (const [effort, n] of counts) {
    if (n > bestN || (n === bestN && effort < bestEffort)) {
      bestEffort = effort;
      bestN = n;
    }
  }
  return { model, reasoningEffort: bestEffort };
}

export function formatModelEffort(info: ModelEffort): string {
  if (!info.model) return "";
  return info.reasoningEffort ? `${info.model} ${info.reasoningEffort}` : info.model;
}

// Words a model id writes in lower case that read as acronyms.
const MODEL_ACRONYMS = new Set(["gpt", "glm", "oss", "vl", "r1", "o1", "o3", "o4"]);

function titleWord(word: string): string {
  const lower = word.toLowerCase();
  if (MODEL_ACRONYMS.has(lower)) return lower.toUpperCase();
  // Sizes and versions such as "4o" or "120b" keep their own case.
  if (/^\d/.test(word)) return word;
  return word.charAt(0).toUpperCase() + word.slice(1);
}

/**
 * A readable name for a model id, by rule rather than per-model tables
 * (the approach of the opencode LiteLLM model formatter): the provider
 * path, date snapshots, and "@" suffixes go; dash-separated version parts
 * join with dots; words take title case. The "claude" family prefix is
 * dropped because the agent's logo already says it, so
 * "claude-opus-4-5-20251101" reads "Opus 4.5". An alias keeps its own name.
 */
export function formatModelName(model: string): string {
  let id = model.trim();
  if (!id || /\s/.test(id)) return id;
  id = id.slice(id.lastIndexOf("/") + 1).replace(/@.*$/, "");
  id = id.replace(/[-_](\d{8}|\d{4}-\d{2}-\d{2}|latest)$/i, "");
  const parts = id.split(/[-_]+/).filter(Boolean);
  if (parts.length > 1 && parts[0]!.toLowerCase() === "claude") parts.shift();
  const words: string[] = [];
  for (const part of parts) {
    const previous = words[words.length - 1];
    if (
      previous !== undefined &&
      /^\d+$/.test(part) &&
      /^\d+(\.\d+)*$/.test(previous) &&
      part.length <= 2
    ) {
      words[words.length - 1] = `${previous}.${part}`;
    } else {
      words.push(part);
    }
  }
  return words.map(titleWord).join(" ");
}

/** A reasoning effort in title case: "medium" reads "Medium". */
export function formatEffortName(effort: string): string {
  return effort ? titleWord(effort) : "";
}
