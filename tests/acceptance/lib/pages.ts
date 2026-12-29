import { expect, type Page } from "@playwright/test";

/** Opens an address, and checks the status of the answer. After a redirect, this is the last answer. */
export async function openPage(page: Page, address: string, status = 200): Promise<void> {
  const answer = await page.goto(address);
  expect(answer?.status(), `status of ${address}`).toBe(status);
}

/** Loads the open page again, and checks the status of the answer. */
export async function reloadPage(page: Page): Promise<void> {
  const answer = await page.reload();
  expect(answer?.status(), `status of ${page.url()} after a reload`).toBe(200);
}
