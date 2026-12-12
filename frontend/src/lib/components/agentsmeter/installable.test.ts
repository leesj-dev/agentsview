// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from "vite-plus/test";
import { applyInstallableHead } from "./installable.js";

describe("applyInstallableHead", () => {
  beforeEach(() => {
    document.head.innerHTML =
      '<meta name="viewport" content="width=device-width, initial-scale=1.0" /><link rel="icon" type="image/svg+xml" href="/favicon.svg" />';
  });

  it("points the favicon, manifest and touch icon under the app's base path", () => {
    applyInstallableHead(document, "/tools/agentsview");
    const icon = document.head.querySelector('link[rel="icon"]');
    expect(icon?.getAttribute("href")).toBe("/tools/agentsview/icons/agentsmeter-192.png");
    expect(icon?.getAttribute("type")).toBe("image/png");
    expect(icon?.getAttribute("sizes")).toBe("192x192");
    expect(document.head.querySelector('link[rel="manifest"]')?.getAttribute("href")).toBe(
      "/tools/agentsview/manifest.json",
    );
    expect(document.head.querySelector('link[rel="apple-touch-icon"]')?.getAttribute("href")).toBe(
      "/tools/agentsview/icons/agentsmeter-180.png",
    );
  });

  it("uses root paths when served without a base path", () => {
    applyInstallableHead(document, "");
    expect(document.head.querySelector('link[rel="manifest"]')?.getAttribute("href")).toBe(
      "/manifest.json",
    );
  });

  it("names the home screen app and reaches under the notch", () => {
    applyInstallableHead(document, "");
    expect(
      document.head
        .querySelector('meta[name="apple-mobile-web-app-title"]')
        ?.getAttribute("content"),
    ).toBe("agentsmeter");
    expect(
      document.head
        .querySelector('meta[name="apple-mobile-web-app-capable"]')
        ?.getAttribute("content"),
    ).toBe("yes");
    expect(document.head.querySelector('meta[name="viewport"]')?.getAttribute("content")).toBe(
      "width=device-width, initial-scale=1.0, viewport-fit=cover",
    );
  });

  it("sets a theme color per color scheme", () => {
    applyInstallableHead(document, "");
    const colors = [...document.head.querySelectorAll('meta[name="theme-color"]')].map((meta) => [
      meta.getAttribute("media"),
      meta.getAttribute("content"),
    ]);
    expect(colors).toEqual([
      ["(prefers-color-scheme: light)", "#D0DFFA"],
      ["(prefers-color-scheme: dark)", "#311406"],
    ]);
  });

  it("adds each tag once when called again", () => {
    applyInstallableHead(document, "");
    applyInstallableHead(document, "");
    expect(document.head.querySelectorAll('link[rel="icon"]')).toHaveLength(1);
    expect(document.head.querySelectorAll('link[rel="manifest"]')).toHaveLength(1);
    expect(document.head.querySelectorAll('meta[name="theme-color"]')).toHaveLength(2);
    expect(document.head.querySelector('meta[name="viewport"]')?.getAttribute("content")).toBe(
      "width=device-width, initial-scale=1.0, viewport-fit=cover",
    );
  });
});
