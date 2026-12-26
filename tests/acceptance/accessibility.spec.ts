import { randomUUID } from "node:crypto";
import { expect, test, type Page, type Route } from "@playwright/test";
import { faultsOf } from "./lib/accessibility.ts";
import { createAccount, createSecondTemporaryAccount, removeAccount } from "./lib/accounts.ts";
import {
  adminUi,
  expectChangePage,
  expectResult,
  field,
  logInNewAdministrator,
  logOutButton,
  openDomain,
  openNewDomain,
  resultOf,
  save,
  startLogin,
} from "./lib/admin-ui.ts";
import { apiToken, authorizationUrl, fillCode, fillPassword } from "./lib/login.ts";
import { administratorApi, type SettingsApi } from "./lib/settings-api.ts";
import { system } from "./lib/system.ts";

// Each test scans its pages in light and dark mode, at 1280 and at 320 pixels. The states of a failed change need a
// disk fault, so failed-apply.spec.ts scans them.
test.beforeEach(() => {
  test.setTimeout(90_000);
});

const valid = { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 } as const;

function newDomain(): string {
  return `w-${randomUUID().slice(0, 13)}.example`;
}

/** Scans the open page. The test goes on after a fault, so that it reports the faults of each page. */
async function check(page: Page, state: string): Promise<void> {
  // FR-015: the page tells screen readers that it is in English.
  await expect.soft(page.locator("html"), state).toHaveAttribute("lang", /^en(?:-|$)/u);
  expect.soft(await faultsOf(page), state).toEqual([]);
}

async function withDomain(): Promise<{ api: SettingsApi; domain: string }> {
  const api = await administratorApi();
  const domain = newDomain();
  await api.apply(domain, valid);
  return { api, domain };
}

test("login page of the admin UI (FR-015, FR-016, Q-16)", async ({ page }) => {
  await page.goto(`${adminUi}/login`);
  await expect(page.getByRole("button", { name: "Log in" })).toBeVisible();
  await check(page, "login page");

  // The same page after the end of a session.
  await logInNewAdministrator(page);
  const other = await page.context().newPage();
  await other.goto(`${adminUi}/domains`);
  await logOutButton(other).click();
  await expect(logOutButton(other)).toBeHidden();
  await page.reload();
  await expect(page.getByRole("button", { name: "Log in" })).toBeVisible();
  await check(page, "login page after the end of a session");
});

test("page for an account without the role (FR-015, FR-016, Q-16)", async ({ page }) => {
  const account = await createAccount({ administrator: false });
  await startLogin(page);
  await fillPassword(page, account);
  await fillCode(page, account);
  await expect(page.getByText(/role (?:is )?missing/iu).first()).toBeVisible();
  await check(page, "Role missing");
});

test("list and forms (FR-015, FR-016, Q-16)", async ({ page }) => {
  const { domain } = await withDomain();
  await logInNewAdministrator(page);
  await expect(page.getByRole("row").filter({ hasText: domain })).toBeVisible();
  await check(page, "list of domains");
  await page.goto(`${adminUi}/domains/new`);
  await expect(field(page, "Domain")).toBeVisible();
  await check(page, "new domain");
  await openDomain(page, domain);
  await expect(field(page, "Next hop")).toHaveValue(valid.nextHop);
  await check(page, "existing domain");
});

test("forms with an error (FR-015, FR-016, Q-16)", async ({ page }) => {
  const { api, domain } = await withDomain();
  await logInNewAdministrator(page);
  await openNewDomain(page, "a..example", "http://mx.example");
  await save(page);
  await expect(field(page, "Domain")).toHaveAttribute("aria-invalid", "true");
  await check(page, "wrong values");

  await openNewDomain(page, domain, valid.nextHop);
  await save(page);
  await expect(field(page, "Domain")).toHaveAttribute("aria-invalid", "true");
  await check(page, "domain that exists");

  await openDomain(page, domain);
  await api.apply(domain, { ...valid, nextHop: "next-hop-2.f2.test:1025" });
  await save(page);
  // Contract of the admin UI, table of the answers.
  await expect(page.getByText("Another person changed this domain.").first()).toBeVisible();
  await check(page, "domain that another person changed");
});

test("waiting and applied change (FR-014, FR-015, FR-016, Q-16)", async ({ page }) => {
  const domain = newDomain();
  await logInNewAdministrator(page);
  // The script of the page asks here for the result. Without an answer, the page stays as it is for the scan.
  const result = `${adminUi}/domains/${domain}/changes/*/result`;
  const held: Route[] = [];
  await page.route(result, (route) => {
    held.push(route);
  });
  await openNewDomain(page, domain, valid.nextHop);
  await save(page);
  await expectChangePage(page, domain);
  await check(page, "waiting");
  await page.unroute(result);
  await page.reload();
  await expect(resultOf(page)).toContainText("applied");
  await check(page, "applied");
});

test("a screen reader announces the new result (FR-014)", async ({ page }) => {
  const domain = newDomain();
  await logInNewAdministrator(page);
  await openNewDomain(page, domain, valid.nextHop);
  const saved = Date.now();
  await save(page);
  await expectChangePage(page, domain);
  // The word changes inside the same element with the role "status" (WCAG 4.1.3). A new page announces nothing.
  await resultOf(page).evaluate((element) => {
    element.dataset["test"] = "same";
  });
  await expectResult(page, "applied", saved);
  await expect(resultOf(page)).toHaveAttribute("data-test", "same");
});

const callback = "http://127.0.0.1:1/callback";

test("login pages of the provider: password, set-up of the code, consent (FR-016, Q-16)", async ({ page }) => {
  const account = await createAccount({ administrator: true });
  await page.goto(authorizationUrl(callback));
  await expect(page.getByLabel("Password", { exact: true })).toBeVisible();
  await check(page, "password");

  const answer = page.waitForResponse((response) => response.request().method() === "POST");
  await fillPassword(page, account, randomUUID());
  await answer;
  await expect(page.getByLabel("Password", { exact: true })).toHaveValue("");
  await check(page, "wrong password");

  await fillPassword(page, account);
  await expect(page.locator("#totpSecret")).toBeAttached();
  await check(page, "set up the one-time code");

  await fillCode(page, account);
  await expect(page.getByRole("button", { name: "Yes" })).toBeVisible();
  await check(page, "consent");
});

test("login page of the provider: one-time code (FR-016, Q-16)", async ({ page, browser }) => {
  const account = await createAccount({ administrator: true });
  const first = await browser.newContext();
  await apiToken(await first.newPage(), account);
  await first.close();
  await page.goto(authorizationUrl(callback));
  await fillPassword(page, account);
  await expect(page.getByLabel("One-time code")).toBeVisible();
  await check(page, "one-time code");
});

test("report only: console pages of the provider for the first administrator (1.9)", async ({ page }, testInfo) => {
  const account = await createSecondTemporaryAccount();
  try {
    const console = `https://${system.loginHost}/admin/master/console/#`;
    // The steps of scenario 1.9: the users of the realm f2, a new user, and the users of the realm master.
    const steps = [
      { path: "/f2/users", sign: page.getByRole("heading", { name: "Users" }) },
      { path: "/f2/users/add-user", sign: page.getByRole("heading", { name: "Create user" }) },
      { path: "/master/users", sign: page.getByRole("heading", { name: "Users" }) },
    ];
    await page.goto(`${console}/f2/users`);
    await fillPassword(page, account);
    for (const { path, sign } of steps) {
      // oxlint-disable no-await-in-loop -- one page.
      await page.goto(`${console}${path}`);
      await expect(sign.first()).toBeVisible({ timeout: 20_000 });
      // An accepted deviation: the faults go into the report, and the test passes.
      const faults = await faultsOf(page);
      testInfo.annotations.push({ type: `faults of ${path}`, description: faults.join("\n") || "none" });
      // oxlint-enable no-await-in-loop
    }
    await testInfo.attach("console-faults.json", { body: JSON.stringify(testInfo.annotations, null, 2) });
  } finally {
    await removeAccount(account, { realm: "master" });
  }
});
