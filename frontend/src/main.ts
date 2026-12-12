import { mount } from "svelte";
import App from "./App.svelte";
import "./fonts.css";
import "@kenn-io/kit-ui/theme.css";
// kit-ui's named themes. Inert until <html> carries data-kit-theme, which
// kit-ui's theme store sets only when a theme name is selected.
import "@kenn-io/kit-ui/themes.css";
import "@kenn-io/kit-ui/mermaid.css";
// The app's own values for kit-ui's tokens in the default look.
import "./theme.css";
import "./app.css";
import { initI18n } from "./lib/i18n/index.js";
import { installPerfFetchInstrumentation } from "./lib/stores/perf.svelte.js";
import { parsePath } from "./lib/stores/router.svelte.js";

const target = document.getElementById("app");

if (!target) {
  throw new Error("Root element 'app' not found. Cannot mount application.");
}

installPerfFetchInstrumentation();
initI18n();

const hostThemeChoice = (
  globalThis as typeof globalThis & {
    __KIT_UI_HOST_THEME_CHOICE__?: { subscribe?: unknown };
  }
).__KIT_UI_HOST_THEME_CHOICE__;
if (typeof hostThemeChoice?.subscribe === "function") {
  document.documentElement.setAttribute("data-kit-host", "");
}

if (parsePath().route === "agentsmeter") {
  // The phone page is its own chunk, so its fonts load only for this route
  // and the app's UI (header, sidebar, polling) never mounts.
  void mountAgentsMeter(target);
} else {
  mount(App, { target });
}

async function mountAgentsMeter(root: HTMLElement): Promise<void> {
  const { default: AgentsMeterPage } =
    await import("./lib/components/agentsmeter/AgentsMeterPage.svelte");
  // Chromium decodes an embedded font only after first paint; wait for the
  // two faces so the wordmark and numbers do not swap in visibly.
  await Promise.race([
    Promise.all([
      document.fonts.load('400 32px "Gloock"'),
      document.fonts.load('300 20px "Geist"'),
    ]),
    new Promise((resolve) => setTimeout(resolve, 1500)),
  ]).catch(() => undefined);
  mount(AgentsMeterPage, { target: root });
}
