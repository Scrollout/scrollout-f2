// Records the calls in each page of Chromium too: node --import <recorder.js> --import <this file> <program>.
// The current folder of the program has the packages of Playwright. The program needs no change.
//
// Each page gives a row to Node.js at the end of the call. So it loses none if it closes, loads again, or goes to another page.
// A call that starts only because the page ends, for example for "pagehide", gives no row: the program of the page stops there.
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { recorder } from "./recorder.js";

/** @import { BrowserContext, Page } from "@playwright/test" */

const load = createRequire(join(process.cwd(), "program.js"));
const { chromium } =
  /** @type {typeof import("@playwright/test")} */
  (load("@playwright/test"));
const script = readFileSync(join(import.meta.dirname, "recorder.js"), "utf8").replace(/^export /mu, "");

/**
 * Waits until the rows of these pages are in the file. The answer of a page comes after all its earlier messages.
 * A page that has ended gives no answer, but its messages are here.
 * @param {readonly Page[]} pages
 * @returns {Promise<void>}
 */
async function waitForRows(pages) {
  const frames = pages.flatMap((page) => page.frames());
  void await Promise.allSettled(frames.map(async (frame) => await frame.evaluate(() => null)));
}

/**
 * Playwright drops the messages of a page as soon as it closes the page.
 * @param {{ close: (options?: { reason?: string }) => Promise<void> }} target - A page, a context, or a browser.
 * @param {() => readonly Page[]} pagesOf
 * @returns {void}
 */
function waitBeforeClose(target, pagesOf) {
  const close = target.close.bind(target);
  target.close = async (options) => {
    await waitForRows(pagesOf());
    await close(options);
  };
}

/**
 * Starts the recorder in each page of the context, before all other scripts.
 * @param {BrowserContext} context
 * @returns {Promise<void>}
 */
async function record(context) {
  void await context.exposeFunction("crapTake", recorder.take);
  void await context.exposeFunction("crapStop", recorder.stop);
  void await context.addInitScript(script);
  waitBeforeClose(context, () => context.pages());
  void context.on("page", (page) => {
    waitBeforeClose(page, () => [page]);
  });
}

const launch = chromium.launch.bind(chromium);
chromium.launch = async (options) => {
  const browser = await launch(options);
  const newContext = browser.newContext.bind(browser);
  // "newPage" of the browser uses it too.
  browser.newContext = async (settings) => {
    const context = await newContext(settings);
    await record(context);
    return context;
  };
  waitBeforeClose(browser, () => browser.contexts().flatMap((context) => context.pages()));
  return browser;
};
