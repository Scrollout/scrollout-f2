import { AxeBuilder } from "@axe-core/playwright";
import type { Page } from "@playwright/test";

/** Light and dark mode, each on a usual screen and at a width of 320 pixels. */
const looks = [
  { colorScheme: "light", width: 1280 },
  { colorScheme: "dark", width: 1280 },
  { colorScheme: "light", width: 320 },
  { colorScheme: "dark", width: 320 },
] as const;

type Look = (typeof looks)[number];

async function show(page: Page, { colorScheme, width }: Look): Promise<void> {
  await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
  await page.setViewportSize({ width, height: 800 });
  // A page can draw its new layout with a script, a moment after the change.
  await page.waitForTimeout(500);
}

async function scan(page: Page): Promise<string[]> {
  /** Rules of axe for WCAG 2.1 Level A and AA (FR-016). */
  const rules = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"];
  const { violations } = await new AxeBuilder({ page }).withTags(rules).analyze();
  return violations.flatMap(({ id, nodes }) => nodes.map((node) => `${id} at ${node.target.join(" ")}`));
}

/** WCAG 1.4.10: at a width of 320 pixels, nothing scrolls in two directions. axe has no rule for it. */
async function scrollsSideways(page: Page): Promise<boolean> {
  return await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
}

/** All faults of the page that is open, in each look. */
export async function faultsOf(page: Page): Promise<string[]> {
  const faults: string[] = [];
  for (const look of looks) {
    const { colorScheme, width } = look;
    // oxlint-disable no-await-in-loop -- the page has one look at a time.
    await show(page, look);
    const found = await scan(page);
    if (width === 320 && (await scrollsSideways(page))) {
      void found.push("the page scrolls sideways");
    }
    // oxlint-enable no-await-in-loop
    void faults.push(...found.map((fault) => `${colorScheme}, ${width} pixels: ${fault}`));
  }
  await show(page, looks[0]);
  return faults;
}
