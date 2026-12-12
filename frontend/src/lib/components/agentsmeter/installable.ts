// Head tags that make the agentsmeter page installable as a phone app. They
// are added only while that page is open, so installing the main AgentsView
// UI keeps its own name and start page.

/** Path of the agentsmeter page, relative to the app's base path. */
export const AGENTSMETER_PATH = "agentsmeter";

const LIGHT_GROUND = "#D0DFFA";
const DARK_GROUND = "#000000";

function ensure<T extends HTMLElement>(doc: Document, selector: string, create: () => T): T {
  const found = doc.head.querySelector<T>(selector);
  if (found) return found;
  const created = create();
  doc.head.appendChild(created);
  return created;
}

function setMeta(doc: Document, name: string, content: string, media?: string): void {
  const selector = media
    ? `meta[name="${name}"][media="${media}"]`
    : `meta[name="${name}"]:not([media])`;
  const meta = ensure(doc, selector, () => {
    const el = doc.createElement("meta");
    el.name = name;
    if (media) el.setAttribute("media", media);
    return el;
  });
  meta.content = content;
}

function setLink(doc: Document, rel: string, href: string, extra?: Record<string, string>): void {
  const link = ensure(doc, `link[rel="${rel}"]`, () => {
    const el = doc.createElement("link");
    el.rel = rel;
    return el;
  });
  link.href = href;
  for (const [key, value] of Object.entries(extra ?? {})) link.setAttribute(key, value);
}

/**
 * Adds the web app manifest link, the iOS home screen tags, the theme color
 * and a viewport that reaches under the notch. Safe to call again. `basePath`
 * is the app's reverse-proxy prefix ("" when served at the root).
 */
export function applyInstallableHead(doc: Document, basePath: string): void {
  setLink(doc, "icon", `${basePath}/icons/agentsmeter-192.png`, {
    type: "image/png",
    sizes: "192x192",
  });
  setLink(doc, "manifest", `${basePath}/manifest.json`);
  setLink(doc, "apple-touch-icon", `${basePath}/icons/agentsmeter-180.png`, { sizes: "180x180" });
  setMeta(doc, "apple-mobile-web-app-capable", "yes");
  setMeta(doc, "mobile-web-app-capable", "yes");
  setMeta(doc, "apple-mobile-web-app-title", "agentsmeter");
  setMeta(doc, "apple-mobile-web-app-status-bar-style", "black-translucent");
  setMeta(doc, "theme-color", LIGHT_GROUND, "(prefers-color-scheme: light)");
  setMeta(doc, "theme-color", DARK_GROUND, "(prefers-color-scheme: dark)");
  const viewport = doc.head.querySelector<HTMLMetaElement>('meta[name="viewport"]');
  if (viewport && !viewport.content.includes("viewport-fit")) {
    viewport.content = `${viewport.content}, viewport-fit=cover`;
  }
}
