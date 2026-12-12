// Model display names, ported from Chronicles' `modelId` and `modelName`
// (src/web/analytics.mjs), which CrossBar also ports (ModelIdentity.swift),
// so the three tools name a model the same way.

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
      /^gemini[- ]4[- ](hydrogen|argon|neon|carbon)(?=$|[- ](?!lite\b|cyber\b)).*/,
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
      .replace(/\b(flash|pro|hydrogen|argon|neon|carbon)\b/g, capitalize);
  if (/^grok[- ]/.test(n)) return n.replace(/^grok/, "Grok").replaceAll("-", " ");
  if (/^kimi[- ]/.test(n))
    return n.replace(/^kimi-k/, "Kimi K").replaceAll("-", " ").replace(/\bcode\b/, "Code");
  if (/^glm-/.test(n))
    return n.toUpperCase().replace(/-FLASHX?/, (word) => (word === "-FLASHX" ? " FlashX" : " Flash"));
  if (/^deepseek-/.test(n))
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
