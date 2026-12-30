// oxlint-disable import/max-dependencies -- a story test uses most of the test library.
import { randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { expect, test } from "@playwright/test";
import { expectReceived } from "./lib/clean-mail.ts";
import { addSlowCheck, fillQueueDisk, freeQueueDisk, removeSettingsCopy, removeSlowCheck } from "./lib/fault.ts";
import { receivedMails, sendMail, type Mail } from "./lib/mail.ts";
import { testMessage, type TestMessage } from "./lib/messages.ts";
import { accepted, badSyntax, closing, noSettings, refusalOf, relayDenied, tryAgain } from "./lib/replies.ts";
import { retryWaits } from "./lib/retry-waits.ts";
import { administratorApi } from "./lib/settings-api.ts";
import type { SmtpResult } from "./lib/smtp-client.ts";
import { freezePart, startPart, startTimes, stopPart, thawPart, waitForNewStart } from "./lib/system.ts";

const run = randomUUID().slice(0, 8);
const domain = `h-${run}.example`;
const otherDomain = `i-${run}.example`;
const recipient = `user@${domain}`;
const sender = "sender@outside.example";

const helpers = ["smtp-access", "content-filter"] as const;
type Helper = (typeof helpers)[number];

async function send(message: TestMessage, options: Partial<Mail> = {}): Promise<SmtpResult> {
  // Longer than the restart of a frozen smtp-access.
  return await sendMail({ from: sender, recipients: [recipient], message: message.text, timeout: 60_000, ...options });
}

/** The client repeats the message, and it gets its normal result: once at the next hop (3.3). */
async function expectNormalResult(message: TestMessage): Promise<void> {
  expect(await receivedMails("next-hop-1", message.id), "the rejected message did not arrive").toHaveLength(0);
  // The cluster needs a moment to send connections to a new pod. Until then, the client gets a 4xx reply and tries again.
  await expect(async () => {
    const result = await send(message);
    if (result.data?.startsWith("2") !== true) {
      expect(refusalOf(result)).toMatch(/^4/u);
    }
    expect(result.data).toMatch(accepted);
  }).toPass({ timeout: 15_000 });
  await expectReceived("next-hop-1", message.id);
}

test.beforeAll(async () => {
  test.setTimeout(90_000);
  const api = await administratorApi();
  void await api.apply(domain, { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 });
  void await api.apply(otherDomain, { nextHop: "next-hop-2.f2.test:1025", spamLevel: 5 });
});

test.beforeEach(() => {
  test.setTimeout(180_000);
});

test.afterEach(async () => {
  await freeQueueDisk();
  await removeSlowCheck();
  for (const part of ["config-read", ...helpers] as const) {
    // oxlint-disable-next-line no-await-in-loop -- smtp-access needs config-read.
    await startPart(part);
  }
  await thawPart("content-filter");
});

interface Fault {
  readonly name: string;
  readonly cause: (helper: Helper) => Promise<void>;
  readonly end: (helper: Helper) => Promise<void>;
}

let startOfHelper = "";

const faults: readonly Fault[] = [
  { name: "stopped", cause: stopPart, end: startPart },
  {
    name: "frozen",
    cause: async (helper) => {
      startOfHelper = await startTimes(helper);
      await freezePart(helper);
    },
    end: async (helper) => {
      // The platform replaces a frozen smtp-access itself (research.md, R8). Nobody else ends this fault.
      await (helper === "smtp-access" ? waitForNewStart(helper, startOfHelper) : thawPart(helper));
    },
  },
];

for (const helper of helpers) {
  for (const { name, cause, end } of faults) {
    test(`${helper} is ${name} before a message (3.2, 3.3, FR-040, FR-043, SC-008, Q-35)`, async () => {
      const message = await testMessage("clean", recipient);
      await cause(helper);
      const rejected = await send(message);
      expect(refusalOf(rejected)).toMatch(helper === "smtp-access" ? tryAgain : closing);
      expect(rejected.data, "no message without a check").toBeUndefined();
      await end(helper);
      await expectNormalResult(message);
    });

    test(`${helper} is ${name} after the recipient of a message (3.2, 3.3, FR-039, FR-040, SC-008, Q-35)`, async () => {
      const message = await testMessage("clean", recipient);
      // The time for the stop of a helper, which ends its open requests first.
      const slow = send(message, { pause: 10_000 });
      await sleep(3000);
      const start = Date.now();
      await cause(helper);
      const done = Date.now();
      const rejected = await slow;
      expect(rejected.recipientsAt, "the recipient came before the fault").toBeLessThan(start);
      expect(rejected.dataAt, "the message came after the fault").toBeGreaterThan(done);
      expect(rejected.recipients).toEqual([expect.stringMatching(/^250 2\.1\.5 /u)]);
      expect(refusalOf(rejected)).toMatch(helper === "smtp-access" ? noSettings : closing);
      await end(helper);
      await expectNormalResult(message);
    });
  }
}

test("an open session gets its normal result as soon as smtp-access runs again (US3/AC3, FR-033)", async () => {
  const message = await testMessage("clean", recipient);
  await stopPart("smtp-access");
  // The time for the start of smtp-access, and for the first connections to its new pod.
  const session = send(message, { repeatAfter: 30_000 });
  await sleep(3000);
  const start = Date.now();
  await startPart("smtp-access");
  const done = Date.now();
  const result = await session;
  expect(result.firstTry?.recipientsAt, "the first try came before the start").toBeLessThan(start);
  expect(result.startAt, "the second try came after the start").toBeGreaterThan(done + 5000);
  expect(result.firstTry?.recipients).toEqual([expect.stringMatching(tryAgain)]);
  expect(result.recipients).toEqual([expect.stringMatching(/^250 2\.1\.5 /u)]);
  expect(result.data).toMatch(accepted);
  await expectReceived("next-hop-1", message.id);
});

test("an open session closes without content-filter, and the next one gets its normal result (US3/AC3, FR-033)", async () => {
  const message = await testMessage("clean", recipient);
  // The time for the stop of content-filter, which ends its open requests first.
  const session = send(message, { repeatAfter: 15_000 });
  await expectReceived("next-hop-1", message.id);
  await stopPart("content-filter");
  const done = Date.now();
  const result = await session;
  expect(result.firstTry?.data, "the session was good before").toMatch(accepted);
  expect(result.startAt, "the second try came after the stop").toBeGreaterThan(done);
  expect(refusalOf(result)).toMatch(closing);
  await startPart("content-filter");
  await expectNormalResult(await testMessage("clean", recipient));
  expect(await receivedMails("next-hop-1", message.id), "only the first try").toHaveLength(1);
});

test("a check of content-filter does not end (3.2, 3.3, FR-040, FR-043, SC-008, Q-35)", async () => {
  const message = await testMessage("clean", recipient);
  await addSlowCheck();
  const start = Date.now();
  const rejected = await send(message);
  const seconds = (Date.now() - start) / 1000;
  expect(refusalOf(rejected)).toMatch(tryAgain);
  // The filter itself ends the check, after 30 seconds. The time limit of the mail server is 40 seconds.
  expect(seconds).toBeGreaterThan(29);
  expect(seconds).toBeLessThan(38);
  await removeSlowCheck();
  await expectNormalResult(message);
});

test("one message goes only to one hosted domain (FR-041)", async () => {
  const other = `user@${otherDomain}`;
  const message = await testMessage("clean", recipient);
  const both = await send(message, { recipients: [recipient, other, `second@${domain}`] });
  expect(both.recipients).toEqual([
    expect.stringMatching(/^250 2\.1\.5 /u),
    expect.stringMatching(/^451 4\.3\.0 .*Multiple destination domains per transaction are not supported$/u),
    expect.stringMatching(/^250 2\.1\.5 /u),
  ]);
  expect(both.data).toMatch(accepted);
  await expectReceived("next-hop-1", message.id);
  expect(await receivedMails("next-hop-2", message.id)).toHaveLength(0);
  // The sender repeats the message for the other domain.
  expect((await send(message, { recipients: [other] })).data).toMatch(accepted);
  await expectReceived("next-hop-2", message.id);
});

test("a rejected recipient does not set the domain of a message (FR-041)", async () => {
  const message = await testMessage("clean", recipient);
  const rejected = [`user%x.example@${otherDomain}`, `x.example!user@${otherDomain}`, `"user@x.example"@${otherDomain}`];
  for (const address of rejected) {
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    const result = await send(message, { recipients: [address, recipient] });
    expect(result.recipients, address).toEqual([expect.stringMatching(relayDenied), expect.stringMatching(/^250 2\.1\.5 /u)]);
    expect(result.data, address).toMatch(accepted);
  }
  await expect.poll(async () => await receivedMails("next-hop-1", message.id)).toHaveLength(rejected.length);
  expect(await receivedMails("next-hop-2", message.id)).toHaveLength(0);
});

test("without settings, each recipient gets a 4xx reply (FR-039)", async () => {
  await stopPart("config-read");
  await stopPart("smtp-access");
  await removeSettingsCopy();
  await startPart("smtp-access");
  const message = await testMessage("clean", recipient);
  for (const address of [recipient, "user@other.example"]) {
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    const result = await send(message, { recipients: [address] });
    expect(refusalOf(result), address).toMatch(tryAgain);
    expect(result.data).toBeUndefined();
  }
  // No settings can make this address correct, so its reply is final also now (edge case "Recipient with a local part that breaks RFC 5321").
  const wrong = await send(message, { recipients: [`first..last@${domain}`] });
  expect(refusalOf(wrong)).toBe(badSyntax);
  expect(wrong.data).toBeUndefined();
  await startPart("config-read");
  await expect.poll(async () => (await send(message)).data, { intervals: retryWaits(), timeout: 30_000 }).toMatch(accepted);
  await expectReceived("next-hop-1", message.id);
  expect(refusalOf(await send(message, { recipients: ["user@other.example"] }))).toMatch(relayDenied);
});

test("a message over the size limit gets a permanent reply (FR-042)", async () => {
  const small = await testMessage("clean", recipient);
  const { ehlo } = await send(small);
  const limit = Number(/^250[- ]SIZE (\d+)/mu.exec(ehlo)?.[1]);
  expect(limit).toBeGreaterThan(0);
  const announced = await send(small, { announcedSize: limit + 1 });
  expect(announced.mail).toMatch(/^552 5\.3\.4 /u);
  void refusalOf(announced);

  const large = await testMessage("clean", recipient);
  const line = "The meeting starts at ten, and each person brings one page of notes.\r\n";
  const text = large.text + line.repeat(Math.ceil(limit / line.length));
  const sent = await send({ ...large, text });
  expect(sent.data).toMatch(/^552 5\.3\.4 /u);
  void refusalOf(sent);
  expect(await receivedMails("next-hop-1", large.id)).toHaveLength(0);
});

test("without disk space for a message, the sender gets a 4xx reply (edge case, FR-043)", async () => {
  const message = await testMessage("clean", recipient);
  await fillQueueDisk();
  const rejected = await send(message);
  expect(rejected.mail).toMatch(/^452 4\.3\.1 /u);
  void refusalOf(rejected);
  await freeQueueDisk();
  await expectNormalResult(message);
});
