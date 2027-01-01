import assert from "node:assert/strict";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { after, before, test } from "node:test";
import { type Browser, chromium, type Page } from "@playwright/test";

// These tests run the scripts of the admin UI in a real browser, with made-up answers and without real waits.

/** An answer to one question of a script. */
interface Answer {
  readonly status: number;
  readonly body: string;
}

const failed: Answer = { status: 503, body: "not available" };
const waiting: Answer = { status: 200, body: "waiting" };
const applied: Answer = { status: 200, body: '<span data-final="">applied</span>' };

function timeLeft(secondsLeft: number): Answer {
  return { status: 200, body: JSON.stringify({ secondsLeft, canExtend: true }) };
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

/** Opens a page with this script. It gets these answers, one after the other. After the last one, no answer comes. */
async function open(script: string, content: string, answers: readonly Answer[], age = 0): Promise<Page> {
  const address = "https://admin.example/domains/a.example/changes/1";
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
      const answer = left.shift();
      if (answer !== undefined) {
        await route.fulfill({ ...answer, contentType: "text/html" });
      }
    }
  });
  await page.coverage.startJSCoverage({ resetOnNavigation: false });
  void await page.goto(address);
  return page;
}

let closedPages = 0;

/** Closes the page. In a run with coverage, Node then also counts the lines that ran in the browser. */
async function close(page: Page): Promise<void> {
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

async function waitsOf(page: Page, count: number): Promise<unknown> {
  void await page.waitForFunction((wanted) => {
    const waits: unknown = Reflect.get(globalThis, "waits");
    return Array.isArray(waits) && waits.length >= wanted;
  }, count);
  return await page.evaluate((): unknown => Reflect.get(globalThis, "waits"));
}

const result = '<div id="result" role="status">waiting</div>';

void test("result.js asks each second, waits longer after each failed answer, and goes back after a good one", async () => {
  const page = await open("result.js", result, [waiting, failed, failed, failed, failed, failed, waiting, failed, applied]);
  await page.locator("[data-final]").waitFor();
  assert.deepEqual(await waitsOf(page, 9), [1000, 1000, 1000, 2000, 4000, 5000, 5000, 1000, 1000]);
  await close(page);
});

void test("result.js asks each 5 seconds after the first minute", async () => {
  const page = await open("result.js", result, [waiting, failed, waiting, applied], 60_000);
  await page.locator("[data-final]").waitFor();
  assert.deepEqual(await waitsOf(page, 4), [5000, 5000, 1000, 5000]);
  await close(page);
});

const dialogs = `
  <dialog id="session-warning"><p role="alert" hidden>fault</p><button>Stay logged in</button></dialog>
  <dialog id="session-last-warning"></dialog>
  <dialog id="session-ended"></dialog>`;

void test("session.js shows its warning also after failed answers", async () => {
  const answers = [timeLeft(308), failed, failed, failed, failed, failed, timeLeft(280), failed, timeLeft(270)];
  const page = await open("session.js", dialogs, answers);
  await page.locator("#session-warning").waitFor();
  assert.deepEqual(await waitsOf(page, 9), [8000, 1000, 2000, 4000, 8000, 10_000, 10_000, 1000, 10_000]);
  assert.equal(await page.locator("#session-warning").isVisible(), true);
  await close(page);
});

void test("session.js shows the end of the session also after failed answers", async () => {
  const page = await open("session.js", dialogs, [timeLeft(280), failed, failed, { status: 403, body: "" }]);
  await page.locator("#session-ended").waitFor();
  assert.deepEqual(await waitsOf(page, 3), [10_000, 1000, 2000]);
  await close(page);
});
