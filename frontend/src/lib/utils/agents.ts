export interface AgentMeta {
  name: string;
  color: string;
  label?: string;
}

// Agents that openusage v0.7.16 colors (TotalSpendPalette) use its brand
// tints; the rest keep their own accents.
export const KNOWN_AGENTS: readonly AgentMeta[] = [
  { name: "claude", color: "var(--accent-clay)" },
  { name: "cowork", color: "var(--accent-clay)", label: "Claude Cowork" },
  { name: "codex", color: "var(--accent-openai)" },
  { name: "codex-cloud", color: "var(--accent-openai)", label: "Codex Cloud" },
  { name: "traex", color: "var(--accent-coral)", label: "TraeX" },
  { name: "augure-code", color: "var(--accent-lime)", label: "Augure Code" },
  {
    name: "open-interpreter",
    color: "var(--accent-pink)",
    label: "Open Interpreter",
  },
  {
    name: "augure-desktop",
    color: "var(--accent-violet)",
    label: "Augure Desktop",
  },
  { name: "copilot", color: "var(--accent-orchid)" },
  { name: "devin", color: "var(--accent-red)", label: "Devin" },
  { name: "evener", color: "var(--accent-teal)", label: "Evener" },
  { name: "gemini", color: "var(--accent-google)" },
  { name: "gemini-apps", color: "var(--accent-google)", label: "Gemini Apps" },
  { name: "opencode", color: "var(--accent-slate)" },
  {
    name: "opencodereview",
    color: "var(--accent-indigo)",
    label: "Open Code Review",
  },
  { name: "kilo", color: "var(--accent-purple)", label: "Kilo" },
  { name: "kilo-legacy", color: "var(--accent-purple)", label: "Kilo (legacy)" },
  { name: "cline", color: "var(--accent-violet)", label: "Cline" },
  { name: "openhands", color: "var(--accent-teal)", label: "OpenHands" },
  { name: "cursor", color: "var(--accent-carbon)" },
  { name: "cursor-ide", color: "var(--accent-carbon)", label: "Cursor IDE" },
  { name: "amp", color: "var(--accent-coral)", label: "Amp" },
  { name: "zencoder", color: "var(--accent-red)", label: "Zencoder" },
  { name: "zed", color: "var(--accent-green)", label: "Zed" },
  {
    name: "vscode-copilot",
    color: "var(--accent-orchid)",
    label: "VS Code Copilot",
  },
  {
    name: "visualstudio-copilot",
    color: "var(--accent-orchid)",
    label: "Visual Studio Copilot",
  },
  { name: "pi", color: "var(--accent-indigo)", label: "Pi" },
  { name: "stepcode", color: "var(--accent-indigo)", label: "StepCode" },
  { name: "direct-api", color: "var(--accent-indigo)", label: "Direct API" },
  { name: "fx", color: "var(--accent-sky)", label: "fx" },
  { name: "tau", color: "var(--accent-amber)", label: "Tau" },
  {
    name: "prime-agent",
    color: "var(--accent-indigo)",
    label: "Prime Agent",
  },
  { name: "qwen", color: "var(--accent-cyan)", label: "Qwen Code" },
  { name: "qwenpaw", color: "var(--accent-cyan)", label: "QwenPaw" },
  {
    name: "deepseek-tui",
    color: "var(--accent-cyan)",
    label: "DeepSeek TUI",
  },
  {
    name: "deepseek-harness",
    color: "var(--accent-cyan)",
    label: "DeepSeek Harness",
  },
  {
    name: "openclaw",
    color: "var(--accent-orange)",
    label: "OpenClaw",
  },
  {
    name: "qclaw",
    color: "var(--accent-orange)",
    label: "QClaw",
  },
  { name: "iflow", color: "var(--accent-sky)", label: "iFlow" },
  { name: "junie", color: "var(--accent-lime)", label: "Junie" },
  { name: "factory", color: "var(--accent-graphite)", label: "Factory Droid" },
  { name: "kimi", color: "var(--accent-cobalt)", label: "Kimi" },
  {
    name: "kimi-work",
    color: "var(--accent-cobalt)",
    label: "Kimi Work",
  },
  { name: "claude-ai", color: "var(--accent-clay)", label: "Claude.ai" },
  { name: "chatgpt", color: "var(--accent-openai)", label: "ChatGPT" },
  { name: "grok-web", color: "var(--accent-steel)", label: "Grok Web" },
  { name: "kiro", color: "var(--accent-lime)", label: "Kiro" },
  { name: "kiro-ide", color: "var(--accent-lime)", label: "Kiro IDE" },
  { name: "cortex", color: "var(--accent-cyan)", label: "Cortex Code" },
  { name: "workbuddy", color: "var(--accent-violet)", label: "WorkBuddy" },
  { name: "codebuddy", color: "var(--accent-azure)", label: "CodeBuddy" },
  { name: "qoder", color: "var(--accent-cyan)", label: "Qoder" },
  { name: "piebald", color: "var(--accent-orange)", label: "Piebald" },
  {
    name: "antigravity",
    color: "var(--accent-google)",
    label: "Antigravity",
  },
  {
    name: "antigravity-cli",
    color: "var(--accent-google)",
    label: "Antigravity CLI",
  },
  { name: "vibe", color: "var(--accent-orange)", label: "Mistral Vibe" },
  {
    name: "posit-assistant",
    color: "var(--accent-indigo)",
    label: "Posit Assistant",
  },
  { name: "roocode", color: "var(--accent-rose)", label: "RooCode" },
  { name: "poolside", color: "var(--accent-cyan)", label: "Poolside" },
  { name: "omnigent", color: "var(--accent-teal)", label: "Omnigent" },
  { name: "codebuff", color: "var(--accent-amber)", label: "Codebuff" },
  { name: "freebuff", color: "var(--accent-sky)", label: "Freebuff" },
  {
    name: "freebuff-desktop",
    color: "var(--accent-pink)",
    label: "Freebuff Desktop",
  },
  {
    name: "crush",
    color: "var(--accent-coral)",
    label: "Charm Crush",
  },
  { name: "muse", color: "var(--accent-sky)", label: "Muse Code" },
  { name: "muse-personal", color: "var(--accent-teal)", label: "Muse Personal" },
];

const agentColorMap = new Map(KNOWN_AGENTS.map((a) => [a.name, a.color]));

const defaultFillColor = "var(--accent-azure)";
const accentForegroundMap = new Map([
  ["var(--accent-blue)", "var(--accent-blue-foreground)"],
  ["var(--accent-azure)", "var(--accent-azure-foreground)"],
  ["var(--accent-rose)", "var(--accent-rose-foreground)"],
  ["var(--accent-purple)", "var(--accent-purple-foreground)"],
  ["var(--accent-amber)", "var(--accent-amber-foreground)"],
  ["var(--accent-green)", "var(--accent-green-foreground)"],
  ["var(--accent-coral)", "var(--accent-coral-foreground)"],
  ["var(--accent-black)", "var(--accent-black-foreground)"],
  ["var(--accent-teal)", "var(--accent-teal-foreground)"],
  ["var(--accent-red)", "var(--accent-red-foreground)"],
  ["var(--accent-indigo)", "var(--accent-indigo-foreground)"],
  ["var(--accent-orange)", "var(--accent-orange-foreground)"],
  ["var(--accent-clay)", "var(--accent-clay-foreground)"],
  ["var(--accent-openai)", "var(--accent-openai-foreground)"],
  ["var(--accent-google)", "var(--accent-google-foreground)"],
  ["var(--accent-orchid)", "var(--accent-orchid-foreground)"],
  ["var(--accent-cobalt)", "var(--accent-cobalt-foreground)"],
  ["var(--accent-carbon)", "var(--accent-carbon-foreground)"],
  ["var(--accent-steel)", "var(--accent-steel-foreground)"],
  ["var(--accent-slate)", "var(--accent-slate-foreground)"],
  ["var(--accent-graphite)", "var(--accent-graphite-foreground)"],
  ["var(--accent-sky)", "var(--accent-sky-foreground)"],
  ["var(--accent-pink)", "var(--accent-pink-foreground)"],
  ["var(--accent-lime)", "var(--accent-lime-foreground)"],
  ["var(--accent-cyan)", "var(--accent-cyan-foreground)"],
  ["var(--accent-violet)", "var(--accent-violet-foreground)"],
]);

export function agentColor(agent: string): string {
  return agentColorMap.get(agent) ?? defaultFillColor;
}

function accentForeground(color: string): string {
  return accentForegroundMap.get(color) ?? "var(--accent-azure-foreground)";
}

/**
 * The color an agent's name is written in: its accent's ink token
 * (--accent-*-ink in app.css), which darkens light-theme accents too faint
 * for text. Falls back to the accent itself if an accent has no ink yet.
 */
export function agentInk(agent: string): string {
  const color = agentColor(agent);
  const accent = /^var\((--accent-[a-z]+)\)$/.exec(color)?.[1];
  return accent ? `var(${accent}-ink, ${color})` : color;
}

export function agentForeground(agent: string): string {
  return accentForeground(agentColor(agent));
}

export function agentLabel(agent: string, override?: string | null): string {
  if (override?.trim()) return override;
  const meta = KNOWN_AGENTS.find((a) => a.name === agent);
  if (meta?.label) return meta.label;
  return agent.charAt(0).toUpperCase() + agent.slice(1);
}

// Ordinary Claude CLI transcripts record entrypoint "cli" on nearly every
// session, so badging it would tag the whole sidebar with noise. Only
// non-default entrypoints (sdk-cli, sdk-py, ...) are worth surfacing.
const DEFAULT_ENTRYPOINT = "cli";

// codex-cloud records where a thread started in the entrypoint; these are
// the product names for the values it writes ("dot" is already its name).
const ENTRYPOINT_LABELS: Record<string, string> = {
  "codex-web": "Codex web",
  "codex-cloud": "Codex cloud",
};

export function entrypointBadge(entrypoint?: string | null): string | null {
  const value = entrypoint?.trim();
  if (!value || value === DEFAULT_ENTRYPOINT) return null;
  return ENTRYPOINT_LABELS[value] ?? value;
}
