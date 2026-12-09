// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vite-plus/test";
import { mount, unmount } from "svelte";
import { msg } from "./test-messages.js";
import SystemBoundaryCard from "../components/system/SystemBoundaryCard.svelte";
import { ALL_BLOCK_TYPES } from "../stores/ui.svelte.js";
import { projectSessionScope } from "../search/session-scope.js";
import { hasVisibleSegments } from "./content-parser.js";
import { buildDisplayItems } from "./display-items.js";
import { isHookProblemMessage, isHookSuccessMessage, isSystemMessage } from "./messages.js";
import { filterDisplayItemsByTranscriptMode } from "./transcript-mode.js";

const hookSubtypes = [
  "hook_success",
  "hook_additional_context",
  "hook_cancelled",
  "stop_hook_summary",
];

const hook = (
  subtype = "hook_success",
  content = "Hook name: Example\n\nStdout:\n  中文 e\u0301 <script>literal</script>\n",
) =>
  msg({
    ordinal: 2,
    is_system: true,
    source_type: subtype === "stop_hook_summary" ? "system" : "attachment",
    source_subtype: subtype,
    content,
  });

let component: ReturnType<typeof mount> | undefined;
afterEach(async () => {
  if (component) await unmount(component);
  component = undefined;
  document.body.innerHTML = "";
});

it("keeps continuation boundaries visible under system", () => {
  const boundary = msg({
    ordinal: 4,
    is_system: true,
    source_type: "system",
    source_subtype: "continuation",
  });
  expect(hasVisibleSegments(boundary, (t) => t === "system")).toBe(true);
  expect(hasVisibleSegments(boundary, (t) => t === "hook")).toBe(false);
});

describe.each(hookSubtypes)("%s output", (subtype) => {
  it("promotes hook output", () => {
    expect(isSystemMessage(hook(subtype))).toBe(false);
    expect(isHookSuccessMessage(hook(subtype))).toBe(true);
  });

  it("uses a localized label", () => {
    const content = hook(subtype).content;
    component = mount(SystemBoundaryCard, {
      target: document.body,
      props: { subtype, content, timestamp: "" },
    });
    expect(document.querySelector("script")).toBeNull();
    expect(document.querySelector(".label")?.textContent).toBe(
      subtype === "stop_hook_summary"
        ? "Stop hook summary"
        : subtype === "hook_cancelled"
          ? "Hook cancelled"
          : "Hook output",
    );
  });
});

it("does not finish a turn or promote an intermediate reply in focused mode", () => {
  const items = buildDisplayItems([
    msg({ ordinal: 0 }),
    msg({ ordinal: 1, role: "assistant", content: "intermediate" }),
    hook(),
    msg({ ordinal: 3, role: "assistant", content: "final" }),
    msg({ ordinal: 4 }),
  ]);
  expect(
    filterDisplayItemsByTranscriptMode(items, "focused").flatMap((item) => item.ordinals),
  ).toEqual([0, 3, 4]);
});

describe("hook filters", () => {
  it("belongs to the Hooks filter independently of the role and system filters", () => {
    expect(hasVisibleSegments(hook(), (t) => t === "hook")).toBe(true);
    expect(hasVisibleSegments(hook(), (t) => t !== "hook")).toBe(false);
  });

  it.each([
    ["a cancelled hook", hook("hook_cancelled", "Hook name: Example\n\nTimed out")],
    ["stop hook errors", hook("stop_hook_summary", "Hook event: Stop\n\nHook errors:\nexit 2")],
    ["a blocking stop hook", hook("stop_hook_summary", "Hook event: Stop\n\nAssistant blocked")],
    ["a stop reason", hook("stop_hook_summary", "Hook event: Stop\n\nStop reason: checks failed")],
  ])("keeps %s visible when the Hooks filter is off", (_, problem) => {
    expect(isHookProblemMessage(problem)).toBe(true);
    expect(hasVisibleSegments(problem, (t) => t !== "hook")).toBe(true);
  });

  it.each([
    ["successful output", hook()],
    ["additional context", hook("hook_additional_context", "Content:\nremember this")],
    [
      "a stop hook that let the assistant continue",
      hook("stop_hook_summary", "Hook event: Stop\n\nAssistant allowed to continue"),
    ],
  ])("hides %s with the Hooks filter", (_, routine) => {
    expect(isHookProblemMessage(routine)).toBe(false);
    expect(hasVisibleSegments(routine, (t) => t !== "hook")).toBe(false);
  });

  it("marks a problem hook card as a warning", () => {
    component = mount(SystemBoundaryCard, {
      target: document.body,
      props: { subtype: "hook_cancelled", content: "Timed out", timestamp: "" },
    });
    expect(document.querySelector(".system-boundary.warning")).not.toBeNull();
  });

  it("uses the same filter for projected transcript rows", () => {
    const rows = [
      msg({ ordinal: 0 }),
      hook(),
      msg({ ordinal: 3, role: "assistant", content: "final" }),
    ];
    const withoutHooks = new Set(ALL_BLOCK_TYPES);
    withoutHooks.delete("hook");
    const hidden = projectSessionScope({
      messages: rows,
      visibleBlocks: withoutHooks,
      hasBlockFilters: true,
    });
    expect(hidden.messages).toEqual([rows[0], rows[2]]);
    expect(hidden.allowsBlock(rows[1]!, "text")).toBe(false);
  });
});
