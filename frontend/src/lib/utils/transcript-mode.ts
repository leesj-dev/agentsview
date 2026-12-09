import type { DisplayItem, MessageItem } from "./display-items.js";
import type { DbMessage as Message } from "../api/generated/index.js";
import { HOOK_SUBTYPES, systemBoundarySubtype } from "./messages.js";
import { parseMessageContent } from "./content-parser.js";

// System rows that arrive while the assistant is still working on the
// current prompt. The Claude parser keeps them on role "user" so analytics
// do not count them as replies, but they are not prompts: a task
// notification reports a background agent finishing, and stop hook feedback
// is injected by tooling. Treating them as turn boundaries split one
// exchange into many and promoted every "still waiting" status line before
// them to a final answer.
const MID_TURN_SYSTEM_SUBTYPES = new Set(["task_notification", "stop_hook", ...HOOK_SUBTYPES]);

function isMidTurnSystemMessage(m: Message): boolean {
  return (
    m.is_system === true && !!m.source_subtype && MID_TURN_SYSTEM_SUBTYPES.has(m.source_subtype)
  );
}

function isPrompt(message: Message): boolean {
  return message.role === "user" && !isMidTurnSystemMessage(message);
}

function emptyGroupStartsTurn(item: DisplayItem): boolean {
  return item.kind === "empty-group" && item.messages.some((message) => message.role === "user");
}

// A thinking row holds reasoning and nothing else: no tool call and no text
// outside its thinking blocks.
function isThinkingOnly(m: Message): boolean {
  if (!m.has_thinking || m.has_tool_use) return false;
  return parseMessageContent(m).every(
    (segment) => segment.type === "thinking" || segment.content.trim() === "",
  );
}

export function filterDisplayItemsByTranscriptMode(
  items: DisplayItem[],
  mode: "normal" | "focused",
  options?: {
    isMessageVisible?: (message: Message) => boolean;
    keepAnswerBeforeTrailingTools?: boolean;
    /** Prompts, by ordinal, whose turn shows all of its work. */
    expandedTurns?: ReadonlySet<number>;
  },
): DisplayItem[] {
  if (mode === "normal") return items;

  const keepAnswerBeforeTrailingTools = options?.keepAnswerBeforeTrailingTools === true;
  const filtered: DisplayItem[] = [];
  let pendingAssistant: MessageItem | null = null;
  let toolAfterPendingAssistant = false;
  // Inside an expanded turn every row passes through until the next prompt
  // or boundary.
  let expanded = false;

  function flushAnswer() {
    if (pendingAssistant && !toolAfterPendingAssistant) {
      filtered.push(pendingAssistant);
    }
    pendingAssistant = null;
    toolAfterPendingAssistant = false;
  }

  for (const item of items) {
    const boundary =
      item.kind === "message"
        ? isPrompt(item.message) || item.message.is_compact_boundary
        : emptyGroupStartsTurn(item);
    if (expanded && !boundary) {
      if (
        item.kind !== "message" ||
        !options?.isMessageVisible ||
        options.isMessageVisible(item.message)
      ) {
        filtered.push(item);
      }
      continue;
    }
    expanded = false;

    if (item.kind === "tool-group") {
      if (pendingAssistant && !keepAnswerBeforeTrailingTools) {
        toolAfterPendingAssistant = true;
      }
      continue;
    }

    // An empty prompt still starts a turn, so a run that holds one closes
    // the pending answer like any prompt and stays visible. A run of empty
    // assistant rows holds no answer and is dropped.
    if (item.kind === "empty-group") {
      if (emptyGroupStartsTurn(item)) {
        flushAnswer();
        filtered.push(item);
      }
      continue;
    }

    // Mid-turn system rows are neither prompts nor answers. Focused mode
    // drops them with the rest of the intermediate work; normal mode still
    // renders them as boundary cards.
    if (isMidTurnSystemMessage(item.message)) {
      continue;
    }

    // Compact-boundary messages are rendered as dividers, not
    // turns. Without this branch they'd be routed through the
    // assistant path (their role is "assistant") and overwrite
    // the previous pending response, so the real answer right
    // before the boundary would disappear from focused mode.
    // Treat them like a turn boundary: flush any pending
    // assistant first so it lands chronologically before the
    // divider, then push the divider itself.
    if (item.message.is_compact_boundary) {
      flushAnswer();
      filtered.push(item);
      continue;
    }

    if (item.message.role === "user" || systemBoundarySubtype(item.message)) {
      flushAnswer();
      filtered.push(item);
      expanded = options?.expandedTurns?.has(item.message.ordinal) ?? false;
      continue;
    }

    if (options?.isMessageVisible && !options.isMessageVisible(item.message)) {
      continue;
    }

    // Codex can end a turn with a response that produced only reasoning.
    // Its thinking row must not replace an answer that would still be shown;
    // it stands in only when the turn has no such answer.
    if (
      pendingAssistant &&
      !toolAfterPendingAssistant &&
      !isThinkingOnly(pendingAssistant.message) &&
      isThinkingOnly(item.message)
    ) {
      continue;
    }

    pendingAssistant = item;
    toolAfterPendingAssistant = false;
  }

  flushAnswer();
  return filtered;
}

export function shouldAutoSwitchTranscriptModeToNormal(
  mode: "normal" | "focused",
  ordinal: number | null,
  visibleItems: DisplayItem[],
  normalVisibleItems: DisplayItem[],
): boolean {
  if (mode !== "focused" || ordinal === null) return false;

  const visible = visibleItems.some((item) => item.ordinals.includes(ordinal));
  if (visible) return false;

  return normalVisibleItems.some((item) => item.ordinals.includes(ordinal));
}

/** The work a focused transcript folds away under one prompt. */
export interface TurnWork {
  /** Tool calls and intermediate messages the focused view hides. */
  steps: number;
  startedAt: string;
  endedAt: string;
}

function itemTimestamp(item: DisplayItem): string {
  return item.kind === "message" ? item.message.timestamp : item.timestamp;
}

function itemSteps(item: DisplayItem): number {
  const group = item.kind === "message" ? [item.message] : item.messages;
  return group.reduce((sum, message) => sum + Math.max(1, message.tool_calls?.length ?? 0), 0);
}

/**
 * Summarizes, per prompt ordinal, the rows of each turn that `focused` leaves
 * out of `normal`: how many steps they hold and when the turn started and
 * ended. Turns with nothing folded are absent.
 */
export function turnWorkByPrompt(
  normal: readonly DisplayItem[],
  focused: readonly DisplayItem[],
): Map<number, TurnWork> {
  const kept = new Set<number>();
  for (const item of focused) for (const ordinal of item.ordinals) kept.add(ordinal);

  const work = new Map<number, TurnWork>();
  let prompt: number | null = null;
  let current: TurnWork | null = null;
  const close = () => {
    if (prompt !== null && current && current.steps > 0) work.set(prompt, current);
    prompt = null;
    current = null;
  };
  for (const item of normal) {
    if (item.kind === "message" && item.message.is_compact_boundary) {
      close();
      continue;
    }
    if (item.kind === "message" && isPrompt(item.message)) {
      close();
      prompt = item.message.ordinal;
      current = { steps: 0, startedAt: item.message.timestamp, endedAt: item.message.timestamp };
      continue;
    }
    if (emptyGroupStartsTurn(item)) {
      close();
      continue;
    }
    if (!current) continue;
    current.endedAt = itemTimestamp(item) || current.endedAt;
    if (!item.ordinals.some((ordinal) => kept.has(ordinal))) current.steps += itemSteps(item);
  }
  close();
  return work;
}
