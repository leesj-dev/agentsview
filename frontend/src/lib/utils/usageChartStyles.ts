import type { UsageSummaryResponse } from "../api/generated/index";
import type { SeriesStyle } from "@kenn-io/kit-ui/utils/palette";
import { orderedChartSeriesStyleMap, type ChartPalette } from "./chartPalette.js";
import { calmSeriesColor } from "./calmSeriesColor.js";
import { branchFilterToken } from "../branchFilters.js";

export interface UsageChartStyleMaps {
  project: ReadonlyMap<string, SeriesStyle>;
  model: ReadonlyMap<string, SeriesStyle>;
  agent: ReadonlyMap<string, SeriesStyle>;
  branch: ReadonlyMap<string, SeriesStyle>;
}

function rankedIds(costs: ReadonlyMap<string, number>): string[] {
  return [...costs.entries()]
    .sort(
      ([leftId, leftCost], [rightId, rightCost]) =>
        rightCost - leftCost || leftId.localeCompare(rightId),
    )
    .map(([id]) => id);
}

export interface UsageChartColorOptions {
  /** Turns a color variable such as `var(--usage-series-blue)` into the
   * current theme's hex. Without it variables pass through, and only hex
   * colors are calmed. */
  resolveColor?: (color: string) => string;
  /** False keeps the palette's exact colors, as high contrast mode needs. */
  calm?: boolean;
  /** Dark theme: see DARK_LIGHTNESS. */
  dark?: boolean;
}

const MUTED = "var(--text-muted)";

// The agentsview palette paints Usage from Tailwind CSS 500 hues, one
// --usage-series-* token (app.css) per project identity accent, so a
// project keeps its hue family. The tokens are already mid-tone fills that
// read in both themes, so they are not calmed. A resolver that does not
// know a token gets the token itself.
const USAGE_SERIES_TOKENS: Readonly<Record<string, string>> = {
  "var(--accent-azure)": "var(--usage-series-blue)",
  "var(--accent-purple)": "var(--usage-series-violet)",
  "var(--accent-amber)": "var(--usage-series-amber)",
  "var(--accent-teal)": "var(--usage-series-teal)",
  "var(--accent-rose)": "var(--usage-series-rose)",
  "var(--accent-green)": "var(--usage-series-green)",
  "var(--accent-indigo)": "var(--usage-series-indigo)",
  "var(--accent-orange)": "var(--usage-series-orange)",
  "var(--accent-sky)": "var(--usage-series-sky)",
  "var(--accent-pink)": "var(--usage-series-pink)",
  "var(--accent-coral)": "var(--usage-series-red)",
  "var(--accent-lime)": "var(--usage-series-lime)",
};

// Dark Matplotlib colors are calmed with full chroma, stepped down to
// mid-tone fills, and alternate two lightness steps by rank, so adjacent
// stacked series differ in lightness as well as hue.
const DARK_LIGHTNESS = [0.94, 0.82] as const;

function seriesColor(color: string, rank: number, options: UsageChartColorOptions): string {
  if (color === MUTED) return color;
  const token = USAGE_SERIES_TOKENS[color];
  if (token) return options.resolveColor?.(token) || token;
  const resolved = options.resolveColor?.(color) || color;
  const calmed = options.dark
    ? calmSeriesColor(resolved, 1, DARK_LIGHTNESS[rank % 2])
    : calmSeriesColor(resolved);
  return calmed === resolved ? color : calmed;
}

// Usage charts fill large areas, so Matplotlib colors are calmed one step and
// the agentsview palette takes its Usage tokens. The color-blind palette
// keeps its exact colors, which were chosen as a set for color-vision
// separation, and high contrast keeps every palette's exact colors.
function usageStyleMap(
  ids: readonly string[],
  palette: ChartPalette,
  options: UsageChartColorOptions,
): ReadonlyMap<string, SeriesStyle> {
  const styles = orderedChartSeriesStyleMap(ids, palette);
  if (palette === "colorblind" || options.calm === false) return styles;
  return new Map(
    [...styles].map(([id, style], rank) => [
      id,
      { ...style, color: seriesColor(style.color, rank, options) },
    ]),
  );
}

function addCost(costs: Map<string, number>, id: string, microdollars: number) {
  costs.set(id, (costs.get(id) ?? 0) + microdollars);
}

export function usageChartStyleMaps(
  summary: UsageSummaryResponse | null,
  palette: ChartPalette,
  options: UsageChartColorOptions = {},
): UsageChartStyleMaps {
  const projects = new Map<string, number>();
  const models = new Map<string, number>();
  const agents = new Map<string, number>();
  const branches = new Map<string, number>();

  for (const item of summary?.projectTotals ?? []) {
    projects.set(item.project_key, item.cost.microdollars);
  }
  for (const item of summary?.modelTotals ?? []) {
    models.set(item.model, item.cost.microdollars);
  }
  for (const item of summary?.agentTotals ?? []) {
    agents.set(item.agent, item.cost.microdollars);
  }
  for (const item of summary?.branchTotals ?? []) {
    branches.set(
      branchFilterToken(item.project_key || item.project, item.branch),
      item.cost.microdollars,
    );
  }

  const dailyProjects = new Map<string, number>();
  const dailyModels = new Map<string, number>();
  const dailyAgents = new Map<string, number>();
  const dailyBranches = new Map<string, number>();
  for (const day of summary?.daily ?? []) {
    for (const item of day.projectBreakdowns ?? []) {
      addCost(dailyProjects, item.project_key, item.cost.microdollars);
    }
    for (const item of day.modelBreakdowns ?? []) {
      addCost(dailyModels, item.modelName, item.cost.microdollars);
    }
    for (const item of day.agentBreakdowns ?? []) {
      addCost(dailyAgents, item.agent, item.cost.microdollars);
    }
    for (const item of day.branchBreakdowns ?? []) {
      addCost(
        dailyBranches,
        branchFilterToken(item.project_key || item.project, item.branch),
        item.cost.microdollars,
      );
    }
  }

  for (const [id, cost] of dailyProjects) projects.set(id, cost);
  for (const [id, cost] of dailyModels) models.set(id, cost);
  for (const [id, cost] of dailyAgents) agents.set(id, cost);
  for (const [id, cost] of dailyBranches) branches.set(id, cost);

  return {
    project: usageStyleMap(rankedIds(projects), palette, options),
    model: usageStyleMap(rankedIds(models), palette, options),
    agent: usageStyleMap(rankedIds(agents), palette, options),
    branch: usageStyleMap(rankedIds(branches), palette, options),
  };
}
