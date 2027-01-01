import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { type Browser, chromium } from "@playwright/test";
import { type Answer, dialogs, openScript, timeLeft, waitsOf } from "./script-page.ts";

// These tests run the scripts of the admin UI in a real browser, with made-up answers and without real waits.

const failed: Answer = { status: 503, body: "not available" };
const waiting: Answer = { status: 200, body: "waiting" };
const applied: Answer = { status: 200, body: '<span data-final="">applied</span>' };

let browser: Browser;
before(async () => {
  browser = await chromium.launch();
});
after(async () => {
  await browser.close();
});

const result = '<div id="result" role="status">waiting</div>';

void test("result.js asks each second, waits longer after each failed answer, and goes back after a good one", async () => {
  const page = await openScript(browser, { script: "result.js", html: result }, [waiting, failed, failed, failed, failed, failed, waiting, failed, applied]);
  await page.locator("[data-final]").waitFor();
  assert.deepEqual(await waitsOf(page, 9), [1000, 1000, 1000, 2000, 4000, 5000, 5000, 1000, 1000]);
  await page.close();
});

void test("result.js asks each 5 seconds after the first minute", async () => {
  const page = await openScript(browser, { script: "result.js", html: result, age: 60_000 }, [waiting, failed, waiting, applied]);
  await page.locator("[data-final]").waitFor();
  assert.deepEqual(await waitsOf(page, 4), [5000, 5000, 1000, 5000]);
  await page.close();
});

void test("session.js shows its warning also after failed answers", async () => {
  const answers = [timeLeft(308), failed, failed, failed, failed, failed, timeLeft(280), failed, timeLeft(270)];
  const page = await openScript(browser, { script: "session.js", html: dialogs }, answers);
  await page.locator("#session-warning").waitFor();
  assert.deepEqual(await waitsOf(page, 9), [8000, 1000, 2000, 4000, 8000, 10_000, 10_000, 1000, 10_000]);
  assert.equal(await page.locator("#session-warning").isVisible(), true);
  await page.close();
});

void test("session.js shows the end of the session also after failed answers", async () => {
  const page = await openScript(browser, { script: "session.js", html: dialogs }, [timeLeft(280), failed, failed, { status: 403, body: "" }]);
  await page.locator("#session-ended").waitFor();
  assert.deepEqual(await waitsOf(page, 3), [10_000, 1000, 2000]);
  await page.close();
});
