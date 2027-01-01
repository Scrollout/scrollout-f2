import { randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { faultsOf } from "./lib/accessibility.ts";
import {
  adminUi,
  expectChangePage,
  expectResult,
  field,
  logInNewAdministrator,
  openDomain,
  openEntry,
  openNewDomain,
  save,
  saveAndWait,
  spamLevel,
} from "./lib/admin-ui.ts";
import { openPage, reloadPage } from "./lib/pages.ts";
import { expectDelivery } from "./lib/clean-mail.ts";
import { breakSettingsDisk, repairSettingsDisk } from "./lib/fault.ts";
import { administratorApi, type Change, type SettingsApi } from "./lib/settings-api.ts";

const before = { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 } as const;
const after = { nextHop: "next-hop-2.f2.test:1025", spamLevel: 5 } as const;

function newDomain(): string {
  return `f-${randomUUID().slice(0, 13)}.example`;
}

let api: SettingsApi;

test.beforeEach(async () => {
  test.setTimeout(90_000);
  await repairSettingsDisk();
  api = await administratorApi();
});

test.afterEach(async () => {
  await repairSettingsDisk();
});

/** Makes a change fail through the API, then ends the fault. */
async function failedChange(domain: string, headers: Record<string, string>): Promise<Change> {
  await breakSettingsDisk();
  const saved = Date.now();
  const stored = await api.call("PUT", `/domains/${domain}`, { headers, body: after });
  expect(stored.status).toBe(202);
  const change = await api.result(stored.headers.get("location") ?? "", saved);
  await repairSettingsDisk();
  expect(change).toMatchObject({ domain, result: "failed" });
  return change;
}

async function versionOf(domain: string): Promise<string> {
  return (await api.call("GET", `/domains/${domain}`)).headers.get("etag") ?? "";
}

/** The newest record of a domain. */
async function lastChange(domain: string): Promise<Change> {
  const [change] = await api.changes(domain);
  if (change === undefined) {
    throw new Error(`${domain} has no change`);
  }
  return change;
}

/** The text that the page of a failed change shows (FR-029, contract of the admin UI). */
function previousInUse(page: Page): Locator {
  return page.getByText("The previous settings are still in use.").first();
}

test("a failed change says so, and mail flows with the previous settings (1.6, FR-029, FR-049, FR-051, Q-07)", async ({ page }) => {
  const domain = newDomain();
  void await api.apply(domain, before);
  const version = await versionOf(domain);
  void await logInNewAdministrator(page);
  await openDomain(page, domain);
  await field(page, "Next hop").fill(after.nextHop);
  await breakSettingsDisk();
  await saveAndWait(page, domain, "failed");
  await expect(previousInUse(page)).toBeVisible();
  // While the fault is still there: the previous settings are active.
  await expectDelivery(domain, "next-hop-1");
  await repairSettingsDisk();

  // The script of the page brings the values in use, without a reload.
  await expect(field(page, "Next hop")).toHaveValue(before.nextHop);
  // The page, the form and the list show the values in use, with a note about the failed change (FR-049).
  await reloadPage(page);
  await expect(field(page, "Next hop")).toHaveValue(before.nextHop);
  await openDomain(page, domain);
  await expect(field(page, "Next hop")).toHaveValue(before.nextHop);
  await expect(page.getByText(/\bfailed\b/u).first()).toBeVisible();
  const entry = await openEntry(page, domain);
  await expect(entry).toContainText(before.nextHop);
  await expect(entry).toContainText("failed");
  await expect(entry).not.toContainText(after.nextHop);

  // The values of the failed change are only in its record (FR-050).
  const [record] = await api.changes(domain);
  expect(record).toMatchObject({ newValues: after, oldValues: before, result: "failed", reason: "cannotStoreRevision" });
  expect(await (await api.call("GET", `/domains/${domain}`)).json()).toEqual({ domain, ...before });
  expect(await versionOf(domain)).toBe(version);
});

test("a new domain that fails is not in the list, and its form keeps the values (FR-029, FR-049, FR-050)", async ({ page }) => {
  const domain = newDomain();
  void await logInNewAdministrator(page);
  await openNewDomain(page, domain, after.nextHop);
  await breakSettingsDisk();
  await saveAndWait(page, domain, "failed");
  await repairSettingsDisk();
  await expect(field(page, "Domain")).toHaveValue(domain);
  // The domain is not in use, so this is the form for a new domain again.
  await expect(field(page, "Domain")).toBeEditable();
  await expect(field(page, "Next hop")).toHaveValue(after.nextHop);
  const changePage = page.url();
  await expect(await openEntry(page, domain)).toHaveCount(0);
  expect((await api.call("GET", `/domains/${domain}`)).status).toBe(404);

  // The administrator can save the same values again.
  await openPage(page, changePage);
  await saveAndWait(page, domain, "applied");
  await expect(await openEntry(page, domain)).toContainText(after.nextHop);
});

test("a change on a waiting one fails with it, and both stay failed (FR-050, FR-051, SC-011)", async ({ page }) => {
  const [first, second] = [newDomain(), newDomain()];
  void await api.apply(first, before);
  void await api.apply(second, before);
  void await logInNewAdministrator(page);
  const other = await page.context().newPage();
  await openDomain(page, first);
  await openDomain(other, second);
  await field(page, "Next hop").fill(after.nextHop);
  await field(other, "Next hop").fill(after.nextHop);
  await breakSettingsDisk();
  const savedFirst = Date.now();
  const stored = page.waitForResponse((response) => response.request().method() === "POST");
  await save(page);
  await stored;
  const savedSecond = Date.now();
  await save(other);
  void await Promise.all([expectChangePage(page, first), expectChangePage(other, second)]);
  // What the administrator enters while a change waits stays there, with the focus.
  const typed = "next-hop-2.f2.test:2525";
  await spamLevel(other, 10).check();
  await field(other, "Next hop").fill(typed);
  void await Promise.all([expectResult(page, "failed", savedFirst), expectResult(other, "failed", savedSecond)]);
  await expect(field(page, "Next hop")).toHaveValue(before.nextHop);
  await expect(field(other, "Next hop")).toHaveValue(typed);
  await expect(field(other, "Next hop")).toBeFocused();
  await expect(spamLevel(other, 10)).toBeChecked();
  await expect(spamLevel(page, before.spamLevel)).toBeChecked();

  const [one, two] = await Promise.all([lastChange(first), lastChange(second)]);
  // The second change was stored while the first one was waiting.
  expect(Date.parse(two.changedAt)).toBeLessThan(Date.parse(one.finishedAt ?? ""));
  expect(one).toMatchObject({ result: "failed", reason: "cannotStoreRevision" });
  expect(two).toMatchObject({ result: "failed", reason: "baseRefused" });

  await repairSettingsDisk();
  // Longer than the longest wait between two rounds of the apply, which is 5 seconds.
  await sleep(10_000);
  for (const domain of [first, second]) {
    // oxlint-disable no-await-in-loop -- one page.
    await expect(await openEntry(page, domain)).toContainText("failed");
    expect((await lastChange(domain)).result).toBe("failed");
    await expectDelivery(domain, "next-hop-1");
    // oxlint-enable no-await-in-loop
  }
});

test("after a failed change, a change to another domain is applied (1.7, FR-050, FR-051, Q-07)", async ({ page }) => {
  const [failed, other] = [newDomain(), newDomain()];
  void await api.apply(failed, before);
  void await failedChange(failed, { "if-match": await versionOf(failed) });
  void await logInNewAdministrator(page);
  await openNewDomain(page, other, after.nextHop);
  await saveAndWait(page, other, "applied");
  await expectDelivery(other, "next-hop-2");
  // The new revision does not have the values of the failed change.
  await expectDelivery(failed, "next-hop-1");
  const entry = await openEntry(page, failed);
  await expect(entry).toContainText(before.nextHop);
  await expect(entry).toContainText("failed");
});

test("the pages of a failed change have no fault of WCAG 2.1 A and AA (FR-014, FR-016, Q-16)", async ({ page }) => {
  // The local system keeps the domains of each earlier run. With 1330 of them, the scans of the list take 90 seconds.
  test.setTimeout(300_000);
  const [changed, added] = [newDomain(), newDomain()];
  void await api.apply(changed, before);
  const change = await failedChange(changed, { "if-match": await versionOf(changed) });
  const add = await failedChange(added, { "if-none-match": "*" });
  void await logInNewAdministrator(page);
  const paths = [
    "/domains",
    `/domains/${changed}`,
    `/domains/${changed}/changes/${change.revision}`,
    `/domains/${added}/changes/${add.revision}`,
  ];
  for (const path of paths) {
    // oxlint-disable no-await-in-loop -- one page.
    await openPage(page, `${adminUi}${path}`);
    await expect(page.getByText(/\bfailed\b/u).first()).toBeVisible();
    expect.soft(await faultsOf(page), path).toEqual([]);
    // oxlint-enable no-await-in-loop
  }
});
