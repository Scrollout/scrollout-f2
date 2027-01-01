import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { type Browser, chromium, type Locator, type Page } from "@playwright/test";
import { type Answer, LateAnswer, noConnection, openScript, type Reply, waitsOf } from "./script-page.ts";

// What a person sees on the page of a change while result.js asks for the result: the word, the form, and the focus.

interface Values {
  readonly domain: string;
  readonly nextHop: string;
  readonly spamLevel: number;
}

/** The fields of the form in admin-ui/templates/form.html. The form of the page has one more field than the new one. */
function formWith({ domain, nextHop, spamLevel }: Values, more = ""): string {
  const levels = [1, 5, 10].map((level) =>
    `<input type="radio" id="spam-level-${level}" name="spamLevel" value="${level}"${level === spamLevel ? " checked" : ""}>`);
  return `<form id="form">
    <input type="text" id="domain" name="domain" value="${domain}">
    <input type="text" id="next-hop" name="nextHop" value="${nextHop}">
    ${levels.join("")}${more}
    <button id="save" type="submit">Save</button></form>`;
}

const sent: Values = { domain: "a.example", nextHop: "new.example:25", spamLevel: 5 };
const inUse: Values = { domain: "a.example", nextHop: "old.example:25", spamLevel: 1 };
const html = `<div id="result" role="status">waiting</div>
  <p id="update-result"><a href="1">Update the result</a></p>
  ${formWith(sent, '<input type="text" id="note">')}`;

const waiting: Answer = { status: 200, body: "waiting" };
const failed: Answer = { status: 200, body: '<span data-final="" data-failed="">failed</span>' };
const newForm: Answer = { status: 200, body: formWith(inUse) };

let browser: Browser;
before(async () => {
  browser = await chromium.launch();
});
after(async () => {
  await browser.close();
});

async function openResult(replies: readonly Reply[]): Promise<Page> {
  return await openScript(browser, { script: "result.js", html }, replies);
}

const nextHop = (page: Page): Locator => page.locator("#next-hop");

/** The values of the form as the person sees them. */
async function valuesOf(page: Page): Promise<Values> {
  return {
    domain: await page.locator("#domain").inputValue(),
    nextHop: await nextHop(page).inputValue(),
    spamLevel: Number(await page.locator("[name=spamLevel]:checked").inputValue()),
  };
}

async function focusOf(page: Page): Promise<string | undefined> {
  return await page.evaluate(() => document.activeElement?.id);
}

void test("after a failed change, the form shows the values in use", async () => {
  const page = await openResult([waiting, failed, newForm]);
  await page.locator("[data-final]").waitFor();
  assert.deepEqual(await valuesOf(page), inUse);
  assert.equal(await page.locator("#result").textContent(), "failed");
  assert.equal(await focusOf(page), "");
  assert.equal(await page.locator("#update-result").count(), 0);
  await page.close();
});

void test("what the person enters before the end of a failed change stays, with the focus", async () => {
  const late = new LateAnswer();
  const page = await openResult([late, newForm]);
  await page.locator("#spam-level-10").check();
  await nextHop(page).fill("typed.example:25");
  late.give(failed);
  await page.locator("[data-final]").waitFor();
  assert.deepEqual(await valuesOf(page), { ...inUse, nextHop: "typed.example:25", spamLevel: 10 });
  assert.equal(await focusOf(page), "next-hop");
  await page.close();
});

void test("the focus on a field that the new form does not have is lost, and the form is there", async () => {
  const late = new LateAnswer();
  const page = await openResult([late, newForm]);
  await page.locator("#note").fill("a note");
  late.give(failed);
  await page.locator("[data-final]").waitFor();
  assert.deepEqual(await valuesOf(page), inUse);
  assert.equal(await focusOf(page), "");
  await page.close();
});

const noForms: Readonly<Record<string, Reply>> = {
  "an error": { status: 503, body: formWith(inUse) },
  "a page without a form": { status: 200, body: "<p>not here</p>" },
  "no connection": noConnection,
};
for (const [name, noForm] of Object.entries(noForms)) {
  void test(`if the question for the form gets ${name}, the page stays as it is, and asks for both again`, async () => {
    const late = new LateAnswer();
    const page = await openResult([failed, noForm, late, newForm]);
    await late.asked;
    assert.deepEqual(await waitsOf(page, 2), [1000, 1000]);
    assert.equal(await page.locator("#result").textContent(), "waiting");
    assert.deepEqual(await valuesOf(page), sent);
    late.give(failed);
    await page.locator("[data-final]").waitFor();
    assert.deepEqual(await valuesOf(page), inUse);
    await page.close();
  });
}
