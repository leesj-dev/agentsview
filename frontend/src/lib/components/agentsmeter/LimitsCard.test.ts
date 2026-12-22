// @vitest-environment jsdom
import { fireEvent, render, screen, within } from "@testing-library/svelte";
import { describe, expect, it, vi } from "vite-plus/test";
import type { LimitsAccount } from "../../api/generated/index.js";
import { buildProviders } from "./limits.js";
import LimitsCard from "./LimitsCard.svelte";

const NOW = Date.parse("2026-12-11T00:00:00Z");
const iso = (hours: number) => new Date(NOW + hours * 3_600_000).toISOString();

function account(
  id: string,
  displayName: string,
  resources: LimitsAccount["resources"],
  extra: Partial<LimitsAccount> = {},
): LimitsAccount {
  return {
    account_id: id,
    provider_kind: id.split("@")[0]!,
    display_name: displayName,
    fetched_at: iso(-0.1),
    observed_at: iso(-0.1),
    stale: false,
    resources,
    ...extra,
  };
}

const session = (used: number, resetsInHours?: number) => ({
  kind: "consumption",
  unit: "percent",
  used,
  limit: 100,
  windowSeconds: 18000,
  ...(resetsInHours === undefined ? {} : { resetsAt: iso(resetsInHours) }),
});

const weekly = (used: number, todayDelta?: number) => ({
  kind: "consumption",
  unit: "percent",
  used,
  limit: 100,
  windowSeconds: 604800,
  resetsAt: iso(78),
  ...(todayDelta === undefined ? {} : { today_delta: todayDelta }),
});

function cardFor(accounts: LimitsAccount[]) {
  const [provider] = buildProviders(accounts, NOW);
  return provider!;
}

describe("LimitsCard", () => {
  const chatgpt = cardFor([
    account(
      "codex@personal",
      "personal@example.com",
      {
        session: session(12, 4),
        weekly: weekly(92, 21),
        credits: { kind: "balance", unit: "credits", available: 821 },
      },
      { plan: "Pro" },
    ),
    account("codex@work", "work@example.com", { session: session(4, 4.8) }, { plan: "Business" }),
  ]);

  it("shows the provider by its product name with each account and plan", () => {
    render(LimitsCard, { provider: chatgpt });
    const card = screen.getByRole("region", { name: "ChatGPT limits" });
    expect(within(card).getByRole("heading", { name: "ChatGPT" })).toBeTruthy();
    expect(within(card).getByText("personal@example.com")).toBeTruthy();
    expect(within(card).getByText("Pro")).toBeTruthy();
    expect(within(card).getByText("work@example.com")).toBeTruthy();
    expect(within(card).getByText("Business")).toBeTruthy();
  });

  it("puts the account nearest its limit first", () => {
    render(LimitsCard, { provider: chatgpt });
    const names = screen.getAllByText(/@example\.com$/).map((el) => el.textContent);
    expect(names).toEqual(["personal@example.com", "work@example.com"]);
  });

  it("draws percent, reset time, today's change and the balance of each row", () => {
    render(LimitsCard, { provider: chatgpt });
    expect(screen.getByText("92%")).toBeTruthy();
    expect(screen.getByText("12%")).toBeTruthy();
    expect(screen.getByText("+21% today")).toBeTruthy();
    expect(screen.getByText("3d 6h")).toBeTruthy();
    expect(screen.getByText("Credits")).toBeTruthy();
    expect(screen.getByText("821")).toBeTruthy();
  });

  it("colors a row's filled ticks by severity", () => {
    const { container } = render(LimitsCard, { provider: chatgpt });
    const bars = [...container.querySelectorAll<HTMLElement>(".bar")];
    // Rows in order: personal session 12%, weekly 92%, work session 4%.
    expect(bars[0]!.style.getPropertyValue("--tick-color")).toBe("var(--am-tick-on)");
    expect(bars[1]!.style.getPropertyValue("--tick-color")).toBe("var(--am-hot)");
  });

  it("fills 28 of 30 ticks for 92% and marks how far the window has run", () => {
    const { container } = render(LimitsCard, { provider: chatgpt });
    const weeklyBar = container.querySelectorAll<HTMLElement>(".bar")[1]!;
    expect(weeklyBar.querySelectorAll(".tick")).toHaveLength(30);
    expect(weeklyBar.querySelectorAll(".tick.on")).toHaveLength(28);
    // 78 of 168 hours remain, so 53.6% of the week has passed.
    const left = weeklyBar.querySelector<HTMLElement>(".pace")!.style.left;
    expect(left).toMatch(/^calc\(53\.5\d*% - 1px\)$/);
  });

  describe("fields the provider did not report", () => {
    const sparse = cardFor([
      account("claude", "solo@example.com", { session: session(10), weekly: weekly(30) }),
    ]);

    it("draws no pace marker, countdown or plan badge instead of zeros", () => {
      const { container } = render(LimitsCard, { provider: sparse });
      const sessionBar = container.querySelectorAll<HTMLElement>(".bar")[0]!;
      expect(sessionBar.querySelector(".pace")).toBeNull();
      const sessionRow = sessionBar.parentElement!;
      expect(within(sessionRow).getByText("10%")).toBeTruthy();
      expect(sessionRow.querySelector(".reset")!.textContent!.trim()).toBe("–");
      expect(container.querySelector(".today")).toBeNull();
      expect(container.querySelectorAll(".badge")).toHaveLength(0);
    });
  });

  it("marks a stale account quietly and drops its today line", () => {
    const stale = cardFor([
      account("claude", "old@example.com", { weekly: weekly(47, 12) }, { stale: true }),
    ]);
    const { container } = render(LimitsCard, { provider: stale });
    expect(screen.getByText("stale")).toBeTruthy();
    expect(container.querySelector(".today")).toBeNull();
    const bar = container.querySelector<HTMLElement>(".bar")!;
    expect(bar.style.getPropertyValue("--tick-color")).toBe("var(--am-tick-off)");
  });

  describe("refresh status", () => {
    const antigravity = cardFor([
      account("antigravity@1", "g@example.com", {
        gemini_5h: session(40, 1.1),
        weekly: weekly(18, 9),
      }),
    ]);

    it("has no refresh button of its own", () => {
      render(LimitsCard, { provider: antigravity, refreshing: true });
      expect(screen.queryByRole("button", { name: /refresh/i })).toBeNull();
    });

    it("keeps the stored readings and says an update is running", () => {
      const { container } = render(LimitsCard, { provider: antigravity, refreshing: true });
      expect(screen.getByText("Updating")).toBeTruthy();
      const rows = [...container.querySelectorAll(".row")];
      expect(rows).toHaveLength(2);
      for (const row of rows) {
        expect(row.querySelector(".reset")!.textContent!.trim()).not.toBe("–");
        expect(row.querySelector(".pace")).not.toBeNull();
      }
    });

    it("shows no status while idle", () => {
      render(LimitsCard, { provider: chatgpt });
      expect(screen.queryByText("Updating")).toBeNull();
    });
  });

  describe("account switching", () => {
    const claude = cardFor([
      account(
        "claude@aaaa1111",
        "Claude · work@example.com",
        { session: session(95, 1) },
        {
          sign_in: { active: true, switchable: false },
        },
      ),
      account(
        "claude@bbbb2222",
        "Claude · home@example.com",
        { session: session(10, 3) },
        {
          sign_in: { active: false, switchable: true },
        },
      ),
      account(
        "claude@cccc3333",
        "Claude · old@example.com",
        { session: session(0) },
        {
          sign_in: { active: false, switchable: false },
        },
      ),
    ]);

    it("marks the signed-in account and offers Switch only where there is a saved sign-in", async () => {
      const onSwitch = vi.fn();
      render(LimitsCard, { provider: claude, onSwitch });

      expect(
        screen.getAllByRole("img", { name: "Claude is signed in to this account" }),
      ).toHaveLength(1);
      const buttons = screen.getAllByRole("button", { name: /^Sign Claude in to/ });
      expect(buttons.map((b) => b.getAttribute("aria-label"))).toEqual([
        "Sign Claude in to home@example.com",
      ]);
      await fireEvent.click(buttons[0]!);
      expect(onSwitch).toHaveBeenCalledWith("claude@bbbb2222");
    });

    it("shows a running switch and its failure under the account", () => {
      render(LimitsCard, {
        provider: claude,
        onSwitch: vi.fn(),
        switchingAccount: "claude@bbbb2222",
        switchError: { accountId: "claude@bbbb2222", message: "Another switch is running" },
      });

      const button = screen.getByRole("button", {
        name: "Sign Claude in to home@example.com",
      });
      expect(button).toHaveProperty("disabled", true);
      expect(button.textContent?.trim()).toBe("Switching…");
      expect(screen.getByRole("alert").textContent).toBe(
        "Could not switch: Another switch is running",
      );
    });

    it("draws no Switch button without a handler", () => {
      render(LimitsCard, { provider: claude });
      expect(screen.queryByRole("button", { name: /^Sign / })).toBeNull();
    });

    it("draws no mark or button for an account the switch command does not report", () => {
      render(LimitsCard, {
        provider: cardFor([account("codex@x", "x@example.com", { session: session(1) })]),
        onSwitch: vi.fn(),
      });
      expect(screen.queryByRole("img", { name: /signed in/ })).toBeNull();
      expect(screen.queryByRole("button", { name: /^Sign / })).toBeNull();
    });
  });
});
