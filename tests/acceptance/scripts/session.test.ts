import assert from "node:assert/strict";
import { test } from "node:test";
import type { Page } from "@playwright/test";
import { type Answer, close, dialogs, failed, noSession, open, timeLeft, waitsOf } from "./browser.ts";

// What a person sees of the session, and what the page sends to extend it.

const content = `<input id="next-hop" value="new.example">${dialogs}`;

/**
 * Opens a page where a person types, and then the warning comes. The script then asks again, and "late" is the answer.
 * The other answers are for the questions after it.
 */
async function openWarning(answers: readonly (Answer | Promise<Answer>)[], late?: Promise<Answer>): Promise<Page> {
  const first = Promise.withResolvers<Answer>();
  const page = await open("session.js", content, [first.promise, late, ...answers]);
  await page.locator("#next-hop").fill("typed.example");
  const next = page.waitForRequest("**/session");
  first.resolve(timeLeft(280));
  void await next;
  assert.equal(await page.locator("#session-warning").isVisible(), true);
  return page;
}

void test("the button extends the session, and the typed text and the focus stay", async () => {
  const page = await openWarning([timeLeft(3600)]);
  const sent = page.waitForRequest("**/session");
  await page.getByRole("button", { name: "Stay logged in" }).click();
  assert.equal((await sent).method(), "POST");
  await page.locator("#session-warning").waitFor({ state: "hidden" });
  // The next warning comes 5 minutes before the new end.
  assert.deepEqual(await waitsOf(page, 2), [10_000, 3_300_000]);
  assert.equal(await page.locator("#next-hop").inputValue(), "typed.example");
  assert.equal(await page.evaluate(() => document.activeElement?.id), "next-hop");
  await close(page);
});

void test("a late answer to an older question does not count after the session is extended", async () => {
  const late = Promise.withResolvers<Answer>();
  const page = await openWarning([timeLeft(3600)], late.promise);
  await page.getByRole("button", { name: "Stay logged in" }).click();
  await page.locator("#session-warning").waitFor({ state: "hidden" });
  const arrived = page.waitForResponse("**/session");
  late.resolve(noSession);
  assert.equal(await (await arrived).finished(), null);
  assert.equal(await page.locator("#session-ended").isVisible(), false);
  await close(page);
});

void test("if the session is not extended, the warning shows a fault until the next good answer", async () => {
  const later = Promise.withResolvers<Answer>();
  const page = await openWarning([failed, later.promise]);
  const fault = page.getByRole("alert");
  assert.equal(await fault.count(), 0);
  await page.getByRole("button", { name: "Stay logged in" }).click();
  await fault.waitFor();
  later.resolve(timeLeft(270));
  await fault.waitFor({ state: "hidden" });
  assert.equal(await page.locator("#session-warning").isVisible(), true);
  await close(page);
});

void test("the key Escape extends the session too, and the warning comes back if this fails", async () => {
  const page = await openWarning([failed]);
  const sent = page.waitForRequest("**/session");
  await page.keyboard.press("Escape");
  assert.equal((await sent).method(), "POST");
  await page.getByRole("alert").waitFor();
  assert.equal(await page.locator("#session-warning").isVisible(), true);
  await close(page);
});

void test("a session that nobody can extend has its own warning, and then shows its end", async () => {
  const later = Promise.withResolvers<Answer>();
  const page = await open("session.js", content, [timeLeft(280, false), later.promise]);
  await page.locator("#session-last-warning").waitFor();
  assert.equal(await page.locator("#session-warning").isVisible(), false);
  later.resolve(timeLeft(0, false));
  await page.locator("#session-ended").waitFor();
  assert.equal(await page.locator("#session-last-warning").isVisible(), false);
  // After the end, the script does not ask again.
  assert.deepEqual(await waitsOf(page, 1), [10_000]);
  await close(page);
});

/** The browser tells the page that a person sees it again, or not. */
async function changeVisibility(page: Page, state: DocumentVisibilityState): Promise<void> {
  await page.evaluate((value) => {
    void Object.defineProperty(document, "visibilityState", { value, configurable: true });
    void document.dispatchEvent(new Event("visibilitychange"));
  }, state);
}

void test("a page that a person sees again asks at once, and a hidden one does not", async () => {
  const page = await openWarning([noSession]);
  const methods: string[] = [];
  void page.on("request", (request) => {
    void methods.push(request.method());
  });
  await changeVisibility(page, "hidden");
  await changeVisibility(page, "visible");
  await page.locator("#session-ended").waitFor();
  assert.deepEqual(methods, ["GET"]);
  await close(page);
});

void test("without one of the dialogs, the script names it and asks nothing", async () => {
  const page = await open("session.js", '<dialog id="session-warning"></dialog>', []);
  const faults = await page.pageErrors();
  assert.deepEqual(faults.map(({ message }) => message), ["the page has no session-last-warning"]);
  await close(page);
});
