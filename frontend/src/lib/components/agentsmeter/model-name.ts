// Model display names and colors, ported from Chronicles' `modelId`,
// `modelName`, and `modelColor` (src/web/analytics.mjs), which CrossBar also
// ports (ModelIdentity.swift), so the three tools name and color a model the
// same way.

/** Normalized model id: Copilot prefixes go, Claude version separators join. */
export function modelId(name: string): string {
  return name
    .replace(/^copilot\//, "")
    .replace(/^github\.copilot-chat\//, "")
    .toLowerCase()
    .replace(
      /^claude-(\d+)(?:[.-](\d+))?-haiku(?=$|-)/,
      (_, major: string, minor: string | undefined) =>
        `claude-haiku-${major}${minor ? "." + minor : ""}`,
    )
    .replace(/(claude-(?:opus|sonnet|haiku|fable|mythos)-\d+)-(\d{1,2})(?=$|-)/, "$1.$2")
    .replace(/^gemini[- ](3\.[5-8])[- ]flash(?=$|[- ](?!lite\b|cyber\b)).*/, "gemini-$1-flash")
    .replace(
      /^gemini[- ]4[- ](hydrogen|helium|argon|neon|carbon)(?=$|[- ](?!lite\b|cyber\b)).*/,
      "gemini-4-$1",
    );
}

const capitalize = (word: string): string => word[0]!.toUpperCase() + word.slice(1);

/**
 * Display name for a model; unknown families keep the original name. Unlike
 * Chronicles, which reads ids without snapshot dates, the archive keeps dated
 * ids ("claude-sonnet-4-20250514"), so the date goes first and a snapshot
 * shares its model's name.
 */
export function modelName(name: string): string {
  const undated = name.replace(/[-_](\d{8}|\d{4}-\d{2}-\d{2}|latest)$/i, "");
  const n = modelId(undated).replace(/^claude-/, "");
  if (n.startsWith("gpt-"))
    return n
      .replace("gpt-", "GPT-")
      .replaceAll("-", " ")
      .replace("GPT ", "GPT-")
      .replace(/\b(astra|sol|terra|luna)\b/g, capitalize);
  if (/^gemini[- ]/.test(n))
    return n
      .replace(/^gemini[- ]/, "Gemini ")
      .replaceAll("-", " ")
      .replace(/\b(flash|pro|hydrogen|helium|argon|neon|carbon)\b/g, capitalize);
  if (/^grok[- ]/.test(n)) return n.replace(/^grok/, "Grok").replaceAll("-", " ");
  if (/^kimi[- ]/.test(n))
    return n
      .replace(/^kimi-k/, "Kimi K")
      .replaceAll("-", " ")
      .replace(/\bcode\b/, "Code");
  if (n.startsWith("glm-"))
    return n
      .toUpperCase()
      .replace(/-FLASHX?/, (word) => (word === "-FLASHX" ? " FlashX" : " Flash"));
  if (n.startsWith("deepseek-"))
    return n
      .replace(/^deepseek-/, "DeepSeek ")
      .replaceAll("-", " ")
      .replace(/\b(v(?=\d)|flash\b|pro\b)/g, capitalize);
  if (n === "muse-spark-open" || n === "meta-models/muse-spark-open-816b-a42b")
    return "Muse Spark Open";
  if (n === "meta-llama/llama-3.3-70b-instruct-turbo") return "Llama 3.3 70B Turbo";
  for (const family of ["opus", "sonnet", "haiku", "fable", "mythos"])
    if (n.startsWith(family + "-"))
      return n
        .replace(family + "-", capitalize(family) + " ")
        .replace(/(\d+)-(\d+)(?=$|-)/, "$1.$2")
        .replaceAll("-", " ");
  return undated;
}

const COLOR_VERSION =
  /(?:gpt|claude-(?:opus|sonnet|haiku|fable)|opus|sonnet|haiku|fable|gemini)[- ](\d+(?:[.-]\d+)?)/;

const TOP_LIGHTNESS_COUNT = 5;

export interface FamilyPalette {
  baseL: number;
  baseC: number;
  stepL: number;
  hue: number;
}

const FAMILY_PALETTES: Record<string, FamilyPalette> = {
  opus: { baseL: 0.52, baseC: 0.22, stepL: 0.08, hue: 306 },
  sonnet: { baseL: 0.68, baseC: 0.14, stepL: 0.06, hue: 68 },
  haiku: { baseL: 0.76, baseC: 0.18, stepL: 0.045, hue: 126 },
  gpt: { baseL: 0.49, baseC: 0.18, stepL: 0.08, hue: 261 },
  "gpt-terra": { baseL: 0.73, baseC: 0.15, stepL: 0.05, hue: 103 },
  "gpt-luna": { baseL: 0.76, baseC: 0.18, stepL: 0.045, hue: 154 },
  "gpt-astra": { baseL: 0.51, baseC: 0.19, stepL: 0.08, hue: 21 },
  gemini: { baseL: 0.68, baseC: 0.12, stepL: 0.06, hue: 203 },
  "gemini-pro": { baseL: 0.43, baseC: 0.24, stepL: 0.1, hue: 274 },
  "gemini-carbon": { baseL: 0.62, baseC: 0.17, stepL: 0.07, hue: 37 },
  fable: { baseL: 0.63, baseC: 0.21, stepL: 0.07, hue: 347 },
};

export interface ModelColorMeta {
  /** Family bucket key for grouping sibling versions (e.g. "opus", "gpt-astra"). */
  family: string;
  /** OKLCH hue angle (0-359). */
  hue: number;
  /** Parsed numeric version for ordering newest -> oldest within a family. */
  version: number;
  /** Whether this model uses dynamic family lightness (false for hash fallback). */
  tiered: boolean;
}

const round3 = (v: number): number => Math.round(v * 1000) / 1000;

/** Perceptual OKLCH lightness and chroma for a model's rank (0 = newest) within its family. */
export function familyOklch(family: string, rank: number): { l: number; c: number } {
  const p = FAMILY_PALETTES[family];
  if (!p) return { l: 0.7, c: 0.14 };
  if (rank < TOP_LIGHTNESS_COUNT) {
    return {
      l: Math.min(0.94, round3(p.baseL + rank * p.stepL)),
      c: round3(p.baseC * (1 - rank * 0.1)),
    };
  }
  const tailBase = Math.min(0.94, p.baseL + (TOP_LIGHTNESS_COUNT - 1) * p.stepL);
  return {
    l: Math.min(0.95, round3(tailBase + (rank - TOP_LIGHTNESS_COUNT + 1) * 0.015)),
    c: round3(p.baseC * 0.35),
  };
}

/** Family OKLCH hue and version metadata for a model. */
export function modelColorMeta(name: string): ModelColorMeta {
  const undated = name.replace(/[-_](\d{8}|\d{4}-\d{2}-\d{2}|latest)$/i, "");
  const n = modelId(undated);
  const versionMatch = COLOR_VERSION.exec(n);
  let version = versionMatch ? Number(versionMatch[1]!.replace("-", ".")) || 0 : 0;
  let family: string | undefined;
  if (n.includes("opus")) family = "opus";
  else if (n.includes("sonnet")) family = "sonnet";
  else if (n.includes("haiku")) family = "haiku";
  else if (n.includes("gpt")) {
    if (n.includes("terra")) family = "gpt-terra";
    else if (n.includes("luna")) family = "gpt-luna";
    else if (n.includes("astra")) family = "gpt-astra";
    else family = "gpt";
  } else if (n.includes("gemini")) {
    if (n.includes("carbon")) family = "gemini-carbon";
    else if (n.includes("neon") || n.includes("argon") || n.includes("pro")) {
      family = "gemini-pro";
      if (n.includes("neon")) version += 0.02;
      else if (n.includes("argon")) version += 0.01;
    } else {
      family = "gemini";
      if (n.includes("helium")) version += 0.01;
    }
  } else if (n.includes("fable")) family = "fable";
  if (family) {
    return { family, hue: FAMILY_PALETTES[family]!.hue, version, tiered: true };
  }
  let sum = 0;
  for (const ch of n) sum = sum * 31 + ch.charCodeAt(0);
  const hash = sum % 360;
  const hue = Number.isNaN(hash) ? 261 : Math.abs(hash);
  return { family: `other:${n}`, hue: Math.trunc(Math.abs(hue)), version, tiered: false };
}

/**
 * Perceptually uniform OKLCH color for a model, anchored to its family's
 * original base color and spaced across the newest 5 versions.
 */
export function modelColor(name: string, familyRank = 0): string {
  const meta = modelColorMeta(name);
  const { l, c } = meta.tiered ? familyOklch(meta.family, familyRank) : { l: 0.7, c: 0.14 };
  return `oklch(${l} ${c} ${meta.hue})`;
}
