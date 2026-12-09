// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vite-plus/test";
import { mount, tick, unmount } from "svelte";
// @ts-ignore
import SystemBoundaryCard from "./SystemBoundaryCard.svelte";

afterEach(() => {
  document.body.innerHTML = "";
});

describe("SystemBoundaryCard", () => {
  it("renders a human label for a known subtype", () => {
    const c = mount(SystemBoundaryCard, {
      target: document.body,
      props: {
        subtype: "continuation",
        content: "This session is being continued from...",
        timestamp: "2026-04-18T12:00:00Z",
      },
    });
    expect(document.body.textContent).toMatch(/Session continuation/);
    unmount(c);
  });

  it("labels a message from another session", () => {
    const c = mount(SystemBoundaryCard, {
      target: document.body,
      props: {
        subtype: "peer_message",
        content: '<cross-session-message from-name="peer">\nhello\n</cross-session-message>',
        timestamp: "2026-04-18T12:00:00Z",
      },
    });
    expect(document.body.textContent).toMatch(/Message from another session/);
    unmount(c);
  });

  it("falls back to the raw subtype when unknown", () => {
    const c = mount(SystemBoundaryCard, {
      target: document.body,
      props: {
        subtype: "future_unknown_subtype",
        content: "anything",
        timestamp: "2026-04-18T12:00:00Z",
      },
    });
    expect(document.body.textContent).toMatch(/future_unknown_subtype/);
    unmount(c);
  });

  it("shows the content and time only once the row is opened", async () => {
    const c = mount(SystemBoundaryCard, {
      target: document.body,
      props: {
        subtype: "stop_hook",
        content: "line one\nline two\nline three",
        timestamp: "2026-04-18T12:00:00Z",
      },
    });
    // The row hides the content and its time until it is opened.
    const row = document.body.querySelector<HTMLButtonElement>("button.system-boundary-row");
    expect(row?.getAttribute("aria-expanded")).toBe("false");
    expect(document.body.querySelector("pre")).toBeNull();
    expect(document.body.querySelector("time")).toBeNull();
    row!.click();
    await tick();
    expect(row?.getAttribute("aria-expanded")).toBe("true");
    expect(document.body.querySelector("pre")?.textContent).toBe("line one\nline two\nline three");
    expect(document.body.querySelector("time")?.getAttribute("datetime")).toBe(
      "2026-04-18T12:00:00Z",
    );
    unmount(c);
  });
});
