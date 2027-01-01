import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { after, before } from "node:test";
import { type Browser, chromium, type Page } from "@playwright/test";

// Runs the scripts of the admin UI in a real browser, with made-up answers and without real waits.

/** An answer to one question of a script. */
export interface Answer {
  readonly status: number;
  readonly body: string;
  /** Without it, the answer is HTML. */
  readonly contentType?: string;
}

export const failed: Answer = { status: 503, body: "not available" };
export const waiting: Answer = { status: 200, body: "waiting" };
/** The script gets this answer if the session has ended. */
export const noSession: Answer = { status: 403, body: "{}", contentType: "application/problem+json" };

export function timeLeft(secondsLeft: number, canExtend = true): Answer {
  return { status: 200, body: JSON.stringify({ secondsLeft, canExtend }), contentType: "application/json" };
}

let browser: Browser;
before(async () => {
  browser = await chromium.launch();
});
after(async () => {
  await browser.close();
});

/** Each random wait is as long as its limit. The page notes each wait, and goes on at once. */
function replaceTime(age: number): void {
  const start = Date.now();
  let isFirst = true;
  Date.now = () => {
    const now = isFirst ? start : start + age;
    isFirst = false;
    return now;
  };
  Math.random = () => 1;
  const setRealTimeout = globalThis.setTimeout;
  const waits: number[] = [];
  void Object.assign(globalThis, {
    waits,
    setTimeout: (run: () => void, wait: number) => {
      void waits.push(wait);
      return setRealTimeout(run, 0);
    },
  });
}

export const address = "https://admin.example/domains/a.example/changes/1";

/**
 * Opens a page with this script. It gets these answers, one after the other. After the last one, no answer comes.
 * For "undefined", no answer comes too. A promise is an answer that comes later.
 */
export async function open(
  script: string,
  content: string,
  answers: readonly (Answer | Promise<Answer> | undefined)[],
  age = 0,
): Promise<Page> {
  const page = await browser.newPage();
  const left = [...answers];
  void await page.addInitScript(replaceTime, age);
  void await page.route("**/*", async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname.startsWith("/static/")) {
      const text = readFileSync(new URL(`../../../admin-ui${pathname}`, import.meta.url), "utf8");
      await route.fulfill({ contentType: "text/javascript", body: text });
    } else if (route.request().url() === address) {
      await route.fulfill({ contentType: "text/html", body: `${content}<script type="module" src="/static/${script}"></script>` });
    } else {
      const answer = await left.shift();
      if (answer !== undefined) {
        await route.fulfill({ contentType: "text/html", ...answer });
      }
    }
  });
  await page.coverage.startJSCoverage({ resetOnNavigation: false });
  void await page.goto(address);
  return page;
}

let closedPages = 0;

/** Closes the page. In a run with coverage, Node then also counts the lines that ran in the browser. */
export async function close(page: Page): Promise<void> {
  const scripts = await page.coverage.stopJSCoverage();
  const folder = process.env["NODE_V8_COVERAGE"];
  if (folder !== undefined) {
    const result = scripts.map(({ url, scriptId, functions }) => {
      const file = new URL(`../../../admin-ui${new URL(url).pathname}`, import.meta.url);
      return { scriptId, url: file.href, functions };
    });
    closedPages += 1;
    // Node reads only files with a name of this form: process, time, number.
    writeFileSync(join(folder, `coverage-${process.pid}-${Date.now()}-${closedPages}.json`), JSON.stringify({ result }));
  }
  await page.close();
}

export async function waitsOf(page: Page, count: number): Promise<unknown> {
  void await page.waitForFunction((wanted) => {
    const waits: unknown = Reflect.get(globalThis, "waits");
    return Array.isArray(waits) && waits.length >= wanted;
  }, count);
  return await page.evaluate((): unknown => Reflect.get(globalThis, "waits"));
}

/** The dialogs of session.js. */
export const dialogs = `
  <dialog id="session-warning"><p role="alert" hidden>fault</p><button>Stay logged in</button></dialog>
  <dialog id="session-last-warning"></dialog>
  <dialog id="session-ended"></dialog>`;
