import { expect, test } from "@playwright/test";

test("aligns dashboard card titles with the top of their controls", async ({ page }) => {
  await page.goto("/");
  for (const selector of [
    ".heatmap-header",
    ".top-header",
    ".shape-header",
    ".trend-header",
    ".velocity-header",
  ]) {
    const header = page.locator(selector);
    const title = header.locator("h3");
    const control = header.getByRole("radiogroup");
    await expect(control, selector).toBeVisible();
    const [titleBox, controlBox] = await Promise.all([title.boundingBox(), control.boundingBox()]);
    expect(Math.abs(titleBox!.y - controlBox!.y), selector).toBeLessThan(1);
  }
});

test("aligns the activity breakdown title with its controls", async ({ page }) => {
  await page.goto("/activity");
  const header = page.locator(".breakdowns-header");
  await expect(header).toBeVisible();
  const [titleBox, controlsBox] = await Promise.all([
    header.locator("h3").boundingBox(),
    header.locator(".panel-actions").boundingBox(),
  ]);
  expect(Math.abs(titleBox!.y - controlsBox!.y)).toBeLessThan(1);
});
