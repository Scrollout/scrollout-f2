import assert from "node:assert/strict";
import { test } from "node:test";
import { type Answer, close, dialogs, failed, noSession, open, timeLeft, waiting, waitsOf } from "./browser.ts";

// The waits between the questions of the scripts.

const applied: Answer = { status: 200, body: '<span data-final="">applied</span>' };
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

void test("session.js shows its warning also after failed answers", async () => {
  const answers = [timeLeft(308), failed, failed, failed, failed, failed, timeLeft(280), failed, timeLeft(270)];
  const page = await open("session.js", dialogs, answers);
  await page.locator("#session-warning").waitFor();
  assert.deepEqual(await waitsOf(page, 9), [8000, 1000, 2000, 4000, 8000, 10_000, 10_000, 1000, 10_000]);
  assert.equal(await page.locator("#session-warning").isVisible(), true);
  await close(page);
});

void test("session.js shows the end of the session also after failed answers", async () => {
  const page = await open("session.js", dialogs, [timeLeft(280), failed, failed, noSession]);
  await page.locator("#session-ended").waitFor();
  assert.deepEqual(await waitsOf(page, 3), [10_000, 1000, 2000]);
  await close(page);
});
