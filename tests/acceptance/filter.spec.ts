import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";
import {
  adminUi,
  logInNewAdministrator,
  openDomain,
  openEntry,
  openNewDomain,
  saveAndWait,
  spamLevel,
} from "./lib/admin-ui.ts";
import { expectDelivery, expectReceived } from "./lib/clean-mail.ts";
import { receivedMails, removeLargeMail, sendMail, type Mail } from "./lib/mail.ts";
import { messageNames, testMessage, type MessageName, type TestMessage } from "./lib/messages.ts";
import { administratorApi, type DomainSettings, type SettingsApi } from "./lib/settings-api.ts";
import type { SmtpResult } from "./lib/smtp-client.ts";
import { startTimes } from "./lib/system.ts";

type Level = DomainSettings["spamLevel"];

const levels: readonly Level[] = [1, 5, 10];
const nextHop = "next-hop-1.f2.test:1025";

/** The replies of contracts/smtp-replies.md, complete. */
const spam = "550 5.7.1 Spam message rejected";
const gtube = "550 5.7.1 Gtube pattern";
const accepted = /^250 2\.0\.0 /u;

/** research.md, R9: what each level does with each message. */
const expected: Record<MessageName, Record<Level, string | RegExp>> = {
  clean: { 1: accepted, 5: accepted, 10: accepted },
  low: { 1: spam, 5: accepted, 10: accepted },
  high: { 1: spam, 5: spam, 10: accepted },
  gtube: { 1: gtube, 5: gtube, 10: gtube },
};

function newDomain(): string {
  return `s-${randomUUID().slice(0, 13)}.example`;
}

interface Sent extends TestMessage {
  readonly sender: string;
  readonly result: SmtpResult;
}

/** Sends a test message. Its sender is new, so a bounce to it is easy to find. */
async function sendTo(domain: string, name: MessageName, options: Partial<Mail> = {}): Promise<Sent> {
  const recipient = `user@${domain}`;
  const sender = `${randomUUID()}@outside.example`;
  const message = await testMessage(name, recipient);
  const result = await sendMail({ from: sender, recipients: [recipient], message: message.text, ...options });
  return { ...message, sender, result };
}

/** The message was not delivered, and its sender got no bounce (FR-035, Q-17). */
async function expectNotDelivered(domain: string, sent: Sent): Promise<void> {
  // A later message to the same domain arrived, so an accepted one would be there too.
  await expectDelivery(domain, "next-hop-1");
  expect(await receivedMails("next-hop-1", sent.id)).toHaveLength(0);
  expect(await receivedMails("outside-mail", sent.sender)).toHaveLength(0);
}

let api: SettingsApi;
const domains: Record<Level, string> = { 1: newDomain(), 5: newDomain(), 10: newDomain() };

test.beforeAll(async () => {
  test.setTimeout(90_000);
  api = await administratorApi();
  for (const level of levels) {
    // oxlint-disable-next-line no-await-in-loop -- one change after the other, as an administrator does.
    await api.apply(domains[level], { nextHop, spamLevel: level });
  }
});

for (const level of levels) {
  for (const name of messageNames) {
    const reply = expected[name][level];
    const isAccepted = reply instanceof RegExp;
    const requirements = name === "gtube" ? "2.1, FR-036, Q-08, Q-17" : "2.5, FR-035, FR-037, Q-17";
    test(`level ${level} ${isAccepted ? "delivers" : "rejects"} "${name}" (${requirements})`, async () => {
      const sent = await sendTo(domains[level], name);
      expect(sent.result.data).toEqual(isAccepted ? expect.stringMatching(reply) : reply);
      await (isAccepted ? expectReceived("next-hop-1", sent.id) : expectNotDelivered(domains[level], sent));
    });
  }
}

test("one control changes the result of the same message, without a restart (2.2, 2.3, 2.4, FR-011, FR-032, SC-004)", async ({ page }) => {
  test.setTimeout(60_000);
  const domain = newDomain();
  await logInNewAdministrator(page);
  await openNewDomain(page, domain, nextHop);
  await spamLevel(page, 1).check();
  await saveAndWait(page, domain, "applied");
  const before = await startTimes();
  const rejected = await sendTo(domain, "low");
  expect(rejected.result.data).toBe(spam);

  await openDomain(page, domain);
  await expect(spamLevel(page, 1)).toBeChecked();
  await spamLevel(page, 10).check();
  await saveAndWait(page, domain, "applied");
  const delivered = await sendTo(domain, "low");
  expect(delivered.result.data).toMatch(accepted);
  await expectReceived("next-hop-1", delivered.id);
  expect(await receivedMails("next-hop-1", rejected.id)).toHaveLength(0);
  expect(await startTimes()).toBe(before);

  await expect((await openEntry(page, domain)).getByRole("cell", { name: /(?:^|\s)10$/u })).toBeVisible();
  expect((await api.changes(domain)).map((change) => change.newValues.spamLevel)).toEqual([10, 1]);
});

test("the control has three levels, and its help text names both risks (FR-011, FR-012)", async ({ page }) => {
  await logInNewAdministrator(page);
  await page.goto(`${adminUi}/domains/new`);
  const group = page.getByRole("radiogroup", { name: "Spam level" });
  await expect(group.getByRole("radio")).toHaveCount(3);
  // "Valid values": a new form shows 5.
  await expect(spamLevel(page, 1)).not.toBeChecked();
  await expect(spamLevel(page, 5)).toBeChecked();
  await expect(spamLevel(page, 10)).not.toBeChecked();
  await expect(group).toHaveAccessibleDescription(/\b1\b[^.]*\breject good mail\b/iu);
  await expect(group).toHaveAccessibleDescription(/\b10\b[^.]*\bmore spam\b/iu);
});

test("a message keeps the level with which it started (FR-038)", async () => {
  const domain = newDomain();
  await api.apply(domain, { nextHop, spamLevel: 1 });
  const slow = sendTo(domain, "low", { pause: 10_000 });
  // The client needs a moment to start. The times below prove the order.
  await new Promise((resolve) => {
    setTimeout(resolve, 2000);
  });
  const start = Date.now();
  await api.apply(domain, { nextHop, spamLevel: 10 });
  const end = Date.now();
  const { result } = await slow;
  expect(result.recipientsAt, "the recipient came before the change").toBeLessThan(start);
  expect(result.dataAt, "the message came after the change").toBeGreaterThan(end);
  expect(result.data).toBe(spam);
  expect((await sendTo(domain, "low")).result.data).toMatch(accepted);
});

/** research.md, R10: a sign that adds at least 2 points. Without it, each message is under the limit of level 1. */
const signs = {
  plain: "Hello, my name is Anna.",
  // Only a filter that parses the HTML sees that the text and the target of the link differ.
  html: '<a href="http://other.example/login">https://www.bank.example/login</a>',
} as const;

/** A message of this size in bytes without `Date` and `Message-ID`, with one more line at its end. */
function largeMessage(type: keyof typeof signs, recipient: string, size: number, lastLine: string): string {
  const start = [
    "From: Sender <sender@outside.example>",
    `To: <${recipient}>`,
    "Subject: large",
    "MIME-Version: 1.0",
    `Content-Type: text/${type}; charset=utf-8`,
    "",
    "",
  ].join("\r\n");
  const line = "The meeting starts at ten, and each person brings one page of notes.\r\n";
  return `${start}${line.repeat(Math.floor((size - start.length - 100) / line.length))}${lastLine}\r\n`;
}

for (const type of ["plain", "html"] as const) {
  test(`the filter reads a ${type} message up to the size limit (FR-042)`, async () => {
    test.setTimeout(120_000);
    const domain = domains[1];
    const { result: small } = await sendTo(domain, "clean");
    // Postfix states its limit in the answer to EHLO (RFC 1870).
    const limit = Number(/^250[- ]SIZE (\d+)/mu.exec(small.ehlo)?.[1]);
    expect(limit).toBeGreaterThan(0);
    // The gateway adds some header lines, so the message stays 16 KB below the limit.
    const size = limit - 16_384;
    const replies: (string | undefined)[] = [];
    for (const lastLine of ["The end.", signs[type]]) {
      const message = largeMessage(type, `user@${domain}`, size, lastLine);
      expect(message.length).toBeGreaterThan(size - 1000);
      // oxlint-disable-next-line no-await-in-loop -- one large message after the other.
      const { result } = await sendTo(domain, "clean", { message, timeout: 60_000 });
      replies.push(result.data);
    }
    expect(replies, "only the last line decides").toEqual([expect.stringMatching(accepted), spam]);
    await removeLargeMail("next-hop-1", domain);
  });
}
