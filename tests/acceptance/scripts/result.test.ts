import assert from "node:assert/strict";
import { test } from "node:test";
import type { Page } from "@playwright/test";
import { address, type Answer, close, dialogs, failed, noSession, open, waiting, waitsOf } from "./browser.ts";

// What a person sees on the page of a change, and what the form then sends.

const notApplied: Answer = { status: 200, body: '<span data-final="" data-failed="">not applied</span>' };

/** The form with the values that are in use. */
function formWith(etag: string, nextHop: string, spamLevel: string): string {
  const levels = ["1", "5", "10"].map((level) => {
    const checked = level === spamLevel ? " checked" : "";
    return `<input type="radio" id="spam-level-${level}" name="spamLevel" value="${level}"${checked}>`;
  });
  return `<form id="form" method="post">
    <input type="hidden" name="etag" value="${etag}">
    <input type="text" id="next-hop" name="nextHop" value="${nextHop}">${levels.join("")}
  </form>`;
}

const content = `<a id="list" href="/domains">Domains</a><div id="result" role="status">waiting</div>${formWith("1", "new.example", "1")}`;
const formInUse: Answer = { status: 200, body: formWith("2", "old.example", "5") };

/** The values that the form would send now. */
async function valuesOf(page: Page): Promise<unknown> {
  return await page.locator("#form").evaluate((form: HTMLFormElement) => Object.fromEntries(new FormData(form)));
}

async function focusOf(page: Page): Promise<string | undefined> {
  return await page.evaluate(() => document.activeElement?.id);
}

void test("after a failed change, the typed text and the focus stay, and the other values are the ones in use", async () => {
  const later = Promise.withResolvers<Answer>();
  const page = await open("result.js", content, [later.promise, formInUse]);
  await page.locator("#next-hop").fill("typed.example");
  later.resolve(notApplied);
  await page.locator("[data-failed]").waitFor();
  assert.equal(await page.locator("#result").textContent(), "not applied");
  assert.deepEqual(await valuesOf(page), { etag: "2", nextHop: "typed.example", spamLevel: "5" });
  assert.equal(await focusOf(page), "next-hop");
  await close(page);
});

void test("after a failed change, the chosen level stays, and the other values are the ones in use", async () => {
  const later = Promise.withResolvers<Answer>();
  const page = await open("result.js", content, [later.promise, formInUse]);
  await page.locator("#spam-level-10").check();
  later.resolve(notApplied);
  await page.locator("[data-failed]").waitFor();
  assert.deepEqual(await valuesOf(page), { etag: "2", nextHop: "old.example", spamLevel: "10" });
  assert.equal(await focusOf(page), "spam-level-10");
  await close(page);
});

void test("without the new form, the word and the old form stay until both answers are there", async () => {
  const later = Promise.withResolvers<Answer>();
  const withoutForm: Answer = { status: 200, body: "<p>no form</p>" };
  const page = await open("result.js", content, [notApplied, failed, notApplied, withoutForm, later.promise, formInUse]);
  await page.locator("#list").focus();
  assert.deepEqual(await waitsOf(page, 3), [1000, 1000, 2000]);
  assert.equal(await page.locator("#result").textContent(), "waiting");
  assert.deepEqual(await valuesOf(page), { etag: "1", nextHop: "new.example", spamLevel: "1" });
  later.resolve(notApplied);
  await page.locator("[data-failed]").waitFor();
  assert.deepEqual(await valuesOf(page), { etag: "2", nextHop: "old.example", spamLevel: "5" });
  // The focus was not in the form, so it does not move there.
  assert.equal(await focusOf(page), "list");
  await close(page);
});

void test("after the end of the session, its dialog opens at once, and the page keeps the typed text", async () => {
  const later = Promise.withResolvers<Answer>();
  const both = `${content}${dialogs}<script type="module" src="/static/session.js"></script>`;
  // session.js asks first, and gets no answer. Its second question comes only from the event of result.js.
  const page = await open("result.js", both, [undefined, later.promise, noSession]);
  await page.locator("#next-hop").fill("typed.example");
  later.resolve(noSession);
  await page.locator("#session-ended").waitFor();
  assert.equal(await page.locator("#result").textContent(), "waiting");
  assert.deepEqual(await valuesOf(page), { etag: "1", nextHop: "typed.example", spamLevel: "1" });
  // No script asks again.
  assert.deepEqual(await waitsOf(page, 1), [1000]);
  await close(page);
});

void test("without the role, the page loads again and shows the reason", async () => {
  const later = Promise.withResolvers<Answer>();
  const page = await open("result.js", content, [waiting, later.promise]);
  const noRole: Answer = { status: 403, body: "<h1>Your account has no role</h1>" };
  void await page.route(address, async (route) => {
    await route.fulfill({ ...noRole, contentType: "text/html" });
  });
  later.resolve(noRole);
  await page.getByRole("heading", { name: "Your account has no role" }).waitFor();
  assert.equal(await page.locator("#form").count(), 0);
  await close(page);
});
