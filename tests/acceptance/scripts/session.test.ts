import assert from "node:assert/strict";
import { after, before, test } from "node:test";
import { type Browser, chromium, type Page } from "@playwright/test";
import { dialogs, LateAnswer, noConnection, openScript, type Reply, timeLeft, waitsOf } from "./script-page.ts";

// What a person sees before the end of the session, and after "Stay logged in".

let browser: Browser;
before(async () => {
  browser = await chromium.launch();
});
after(async () => {
  await browser.close();
});

/** Opens a page with the warning. Its next question is still open. The actions of the person get these replies. */
async function openWarning(replies: readonly Reply[]): Promise<{ page: Page; late: LateAnswer }> {
  const late = new LateAnswer();
  const page = await openScript(browser, { script: "session.js", html: dialogs }, [timeLeft(280), late, ...replies]);
  await page.locator("#session-warning").waitFor();
  await late.asked;
  return { page, late };
}

/** Waits until the page has used each answer that is there. It does so before it draws the second next picture. */
async function waitForPicture(page: Page): Promise<void> {
  void await page.evaluate(async () => {
    const { promise, resolve } = Promise.withResolvers<number>();
    void requestAnimationFrame(() => {
      void requestAnimationFrame(resolve);
    });
    return await promise;
  });
}

async function isVisible(page: Page, selector: string): Promise<boolean> {
  return await page.locator(selector).isVisible();
}

void test("\"Stay logged in\" closes the warning, and a late answer of an earlier question does not open it again", async () => {
  const { page, late } = await openWarning([timeLeft(3600)]);
  await page.getByRole("button", { name: "Stay logged in" }).click();
  await page.locator("#session-warning").waitFor({ state: "hidden" });
  const arrived = page.waitForResponse((response) => response.request().method() === "GET");
  late.give(timeLeft(270));
  void await (await arrived).finished();
  await waitForPicture(page);
  assert.equal(await isVisible(page, "#session-warning"), false);
  await page.close();
});

const faults: Readonly<Record<string, Reply>> = {
  "an error": { status: 503, body: "not available" },
  "an answer that is no JSON": { status: 200, body: "<p>not here</p>" },
  "no connection": noConnection,
};
for (const [name, fault] of Object.entries(faults)) {
  void test(`if "Stay logged in" gets ${name}, the warning says so, and a second try helps`, async () => {
    const next = new LateAnswer();
    const { page } = await openWarning([fault, next, timeLeft(3600)]);
    const button = page.getByRole("button", { name: "Stay logged in" });
    await button.click();
    await page.getByText("The session was not extended").waitFor();
    assert.equal(await isVisible(page, "#session-warning"), true);
    // The script asks again by itself. The person does not wait for this answer.
    await next.asked;
    await button.click();
    await page.locator("#session-warning").waitFor({ state: "hidden" });
    await page.close();
  });
}

void test("the key Escape extends the session, and the warning comes back if that fails", async () => {
  const { page } = await openWarning([{ status: 503, body: "not available" }]);
  await page.keyboard.press("Escape");
  await page.getByText("The session was not extended").waitFor();
  assert.equal(await isVisible(page, "#session-warning"), true);
  await page.close();
});

void test("if a question of the script itself gets no answer, the warning shows no fault", async () => {
  const { page, late } = await openWarning([]);
  late.give({ status: 503, body: "not available" });
  // The second wait starts after this answer.
  assert.deepEqual(await waitsOf(page, 2), [10_000, 1000]);
  assert.equal(await isVisible(page, "#session-warning"), true);
  assert.equal(await page.getByText("The session was not extended").isVisible(), false);
  await page.close();
});

void test("if the session has ended before \"Stay logged in\", the page says so", async () => {
  const { page } = await openWarning([{ status: 403, body: "" }]);
  await page.getByRole("button", { name: "Stay logged in" }).click();
  await page.locator("#session-ended").waitFor();
  assert.equal(await isVisible(page, "#session-warning"), false);
  await page.close();
});

void test("the script goes on after an answer that is no JSON", async () => {
  const page = await openScript(browser, { script: "session.js", html: dialogs }, [{ status: 200, body: "<p>not here</p>" }, noConnection, timeLeft(0)]);
  await page.locator("#session-ended").waitFor();
  await page.close();
});
