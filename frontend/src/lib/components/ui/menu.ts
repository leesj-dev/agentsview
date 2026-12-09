import { getContext, setContext } from "svelte";

export type MenuAlign = "start" | "end";

/** A viewport point a trigger-less menu opens at (context menus). */
export interface MenuAnchorPoint {
  x: number;
  y: number;
}

interface MenuContext {
  readonly align: MenuAlign;
  readonly anchor: MenuAnchorPoint | undefined;
  readonly returnFocus: HTMLElement | undefined;
}

const menuKey = Symbol("ui-menu");

export function setMenuContext(context: MenuContext): void {
  setContext(menuKey, context);
}

export function getMenuContext(): MenuContext {
  return (
    getContext<MenuContext | undefined>(menuKey) ?? {
      align: "start",
      anchor: undefined,
      returnFocus: undefined,
    }
  );
}

/** A zero-size box at the point, for floating-ui to place the menu against. */
export function pointAnchor(point: MenuAnchorPoint): { getBoundingClientRect: () => DOMRect } {
  return { getBoundingClientRect: () => new DOMRect(point.x, point.y, 0, 0) };
}
