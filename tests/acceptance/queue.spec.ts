// oxlint-disable max-lines -- one part of the acceptance tests is one file.
// oxlint-disable import/max-dependencies -- a story test uses most of the test library.
import { randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { expect, test } from "@playwright/test";
import { expectReceived } from "./lib/clean-mail.ts";
import { keepSettingsCopy, returnToEarlierSettings } from "./lib/fault.ts";
import { textLines } from "./lib/logs.ts";
import { rawMail, receivedMails, rejectRecipients, sendMail, sendMails, type Mail } from "./lib/mail.ts";
import { testMessage, type TestMessage } from "./lib/messages.ts";
import { expectAfterRetry, expireMail, flushQueue, queuedMail, queueId, waitForDelay } from "./lib/queue.ts";
import { accepted, relayDenied } from "./lib/replies.ts";
import { administratorApi, type SettingsApi } from "./lib/settings-api.ts";
import { crashPart, restartPart, startPart, startServer, stopPart, stopServer, waitForPart } from "./lib/system.ts";

const working = { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 } as const;
/** The tests stop this next hop, or let it refuse mail. */
const faulty = { nextHop: "next-hop-2.f2.test:1025", spamLevel: 5 } as const;
const plain = { nextHop: "next-hop-plain.f2.test:1025", spamLevel: 5 } as const;

function newDomain(): string {
  return `q-${randomUUID().slice(0, 13)}.example`;
}

let api: SettingsApi;

test.beforeEach(async () => {
  test.setTimeout(240_000);
  api = await administratorApi();
});

test.afterEach(async () => {
  await startPart("config-read");
  await startPart("smtp-access");
  await startServer("next-hop-2");
  await waitForPart("mta-in");
  await expect(async () => {
    await rejectRecipients("next-hop-2", false);
  }).toPass({ timeout: 20_000 });
});

interface Waiting extends TestMessage {
  readonly sender: string;
  readonly queueId: string;
}

/** Sends a clean message that gets `250`. Its sender is new, so a bounce to it is easy to find. */
async function sendAccepted(domain: string, from = `${randomUUID()}@outside.example`, header = ""): Promise<Waiting> {
  const recipient = `user@${domain}`;
  const message = await testMessage("clean", recipient);
  const result = await sendMail({ from, recipients: [recipient], message: header + message.text });
  expect(result.data).toMatch(accepted);
  return { ...message, sender: from, queueId: queueId(result.data) };
}

/** The bounce for a message, at the server of its sender (FR-047). */
async function expectBounce(sent: Waiting, reason: RegExp): Promise<void> {
  await expectReceived("outside-mail", sent.sender);
  const [bounce] = await receivedMails("outside-mail", sent.sender);
  const text = await rawMail("outside-mail", bounce?.ID ?? "");
  expect(text).toMatch(/^From: .*MAILER-DAEMON@mx\.f2\.test/imu);
  expect(text).toMatch(reason);
  expect(text, "the message is named in it").toContain(sent.id);
  expect(text.toLowerCase(), "no internal header").not.toContain("x-f2-revision");
  expect(await queuedMail(sent.queueId)).toBeUndefined();
}

/** Forty sessions that end one after the other, so the fault meets each step of a session. */
async function sendSlowly(domain: string): Promise<string[]> {
  const mails = await Promise.all(
    Array.from({ length: 40 }, async (_, index): Promise<Mail> => {
      const recipient = `user-${index}@${domain}`;
      const { text } = await testMessage("clean", recipient);
      return { from: "sender@outside.example", recipients: [recipient], message: text, pause: index * 150 };
    }),
  );
  const results = await sendMails(mails);
  return mails.flatMap((mail, index) => (accepted.test(results[index]?.data ?? "") ? mail.recipients : []));
}

/** Messages get 250 while the next hop is down. Then the mail server stops, and each of them must arrive later. */
async function expectNoLoss(stop: (part: "mta-in") => Promise<void>): Promise<void> {
  const domain = newDomain();
  void await api.apply(domain, faulty);
  // So no message is delivered before the fault.
  await stopServer("next-hop-2");
  const sending = sendSlowly(domain);
  await sleep(3000);
  await stop("mta-in");
  const recipients = await sending;
  expect(recipients.length, "messages with 250").toBeGreaterThan(0);
  await waitForPart("mta-in");
  await startServer("next-hop-2");
  await expectAfterRetry("next-hop-2", domain, recipients.length);
  const received = (await receivedMails("next-hop-2", domain)).flatMap((mail) => mail.To.map((to) => to.Address));
  expect(received).toEqual(expect.arrayContaining(recipients));
}

test("each message with 250 arrives after a restart of the mail server (3.4, FR-045, SC-006, Q-18)", async () => {
  await expectNoLoss(restartPart);
});

test("each message with 250 arrives after a crash of the mail server (3.4, FR-045, SC-006, Q-18)", async () => {
  await expectNoLoss(crashPart);
});

test("mail waits for a next hop that is down (3.5, FR-045, SC-006)", async () => {
  const domain = newDomain();
  void await api.apply(domain, faulty);
  await stopServer("next-hop-2");
  const sent = await sendAccepted(domain);
  void await waitForDelay(sent.queueId);
  await startServer("next-hop-2");
  await expectAfterRetry("next-hop-2", sent.id);
  await expect.poll(async () => await queuedMail(sent.queueId)).toBeUndefined();
  expect(await receivedMails("next-hop-2", sent.id)).toHaveLength(1);
  expect(await receivedMails("outside-mail", sent.sender), "no bounce").toHaveLength(0);
});

test("mail waits for a next hop whose DNS name does not exist (FR-045, FR-047)", async () => {
  const domain = newDomain();
  void await api.apply(domain, { ...working, nextHop: `${randomUUID()}.f2.test:1025` });
  const [sent, old] = [await sendAccepted(domain), await sendAccepted(domain)];
  const reason = /Host or domain name not found/u;
  for (const mail of [sent, old]) {
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    expect(await waitForDelay(mail.queueId)).toMatch(reason);
  }
  const log = await deliveriesTo(`user@${domain}`);
  expect(log).toMatch(reason);
  expect(log).toMatch(/dsn=4\.4\.4, status=deferred/u);
  expect(log).not.toContain("status=bounced");
  expect(await receivedMails("outside-mail", sent.sender), "no bounce").toHaveLength(0);
  // The time in the queue ends in the same way as for a next hop that is down.
  await expireMail(old.queueId);
  await expectBounce(old, reason);
  // The other message is still complete: it reaches a next hop that has a name.
  void await api.apply(domain, working);
  // Postfix keeps its last lookup for 30 s.
  await sleep(31_000);
  await expectAfterRetry("next-hop-1", sent.id);
  expect(await receivedMails("outside-mail", sent.sender), "no bounce").toHaveLength(0);
});

/** Postfix takes each of these for a permanent error. It looks for a loop only on port 25. */
const dnsFaults = [
  { what: "gives a DNS error", nextHop: "dns-error.f2.test:1025", reason: /Non-recoverable error/u, status: "4.4.3" },
  { what: "leads to the mail server itself", nextHop: "loopback.f2.test:25", reason: /loops back to myself/u, status: "4.4.6" },
] as const;

async function expectToWait({ nextHop, reason, status }: (typeof dnsFaults)[number]): Promise<void> {
  const domain = newDomain();
  void await api.apply(domain, { ...working, nextHop });
  const sent = await sendAccepted(domain);
  expect(await waitForDelay(sent.queueId)).toMatch(reason);
  expect(await deliveriesTo(`user@${domain}`)).toContain(`dsn=${status}, status=deferred`);
  // The message is still complete: it reaches a next hop with a correct name.
  void await api.apply(domain, working);
  // Postfix keeps its last lookup for 30 s.
  await sleep(31_000);
  await expectAfterRetry("next-hop-1", sent.id);
  expect(await receivedMails("outside-mail", sent.sender), "no bounce").toHaveLength(0);
}

for (const fault of dnsFaults) {
  test(`mail waits for a next hop whose name ${fault.what} (FR-045, FR-047)`, async () => { await expectToWait(fault); });
}

test("waiting mail goes to the new next hop (3.6, FR-046, Q-46)", async () => {
  const domain = newDomain();
  void await api.apply(domain, faulty);
  await stopServer("next-hop-2");
  const sent = [await sendAccepted(domain), await sendAccepted(domain)];
  void await Promise.all(sent.map(async (mail) => await waitForDelay(mail.queueId)));
  void await api.apply(domain, working);
  await startServer("next-hop-2");
  // Postfix keeps its last lookup for 30 s. Without a test, the next attempt comes after 300 s at the earliest.
  await sleep(31_000);
  await expectAfterRetry("next-hop-1", domain, sent.length);
  for (const mail of sent) {
    // oxlint-disable no-await-in-loop -- one after the other gives one clear message.
    expect(await receivedMails("next-hop-1", mail.id)).toHaveLength(1);
    expect(await receivedMails("next-hop-2", mail.id)).toHaveLength(0);
    // oxlint-enable no-await-in-loop
  }
});

/** Lines of the mail server about the delivery to an address. */
async function deliveriesTo(address: string): Promise<string> {
  return (await textLines("mta-in")).filter((line) => line.includes(`to=<${address}>`)).join("\n");
}

test("mail waits if its domain leaves the settings in use, and only a bounce goes to an outside server (edge case, FR-047, FR-058)", async () => {
  test.setTimeout(400_000);
  const [hosted, domain] = [newDomain(), `${randomUUID().slice(0, 13)}.outside.example`];
  void await api.apply(hosted, working);
  await keepSettingsCopy();
  // For this domain, DNS names the server "outside-mail", which offers no encryption.
  void await api.apply(domain, faulty);
  await stopServer("next-hop-2");
  const [usual, withoutSender, toOutside, toHosted, later] = [
    await sendAccepted(domain),
    await sendAccepted(domain, ""),
    await sendAccepted(domain),
    await sendAccepted(domain, `sender@${hosted}`),
    await sendAccepted(domain),
  ];
  const all = [usual, withoutSender, toOutside, toHosted, later];
  void await Promise.all(all.map(async (mail) => await waitForDelay(mail.queueId)));
  await returnToEarlierSettings();
  const rejected = await sendMail({ from: "sender@outside.example", recipients: [`user@${domain}`] });
  expect(rejected.recipients, "the domain is not hosted now").toEqual([expect.stringMatching(relayDenied)]);
  // Postfix keeps its last lookup for 30 s.
  await sleep(31_000);

  await flushQueue();
  for (const mail of [usual, withoutSender]) {
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    await expect.poll(async () => (await queuedMail(mail.queueId))?.recipients[0]?.delay_reason).toContain("The next hop is not known now");
  }
  await expireMail(toOutside.queueId);
  await expectBounce(toOutside, /\S/u);
  // The returned message names an address in "To" that is not hosted now. It does not change the way of the bounce.
  await expireMail(toHosted.queueId);
  await expectReceived("next-hop-1", toHosted.sender);
  expect(await deliveriesTo(toHosted.sender)).toMatch(/relay=next-hop-1\.f2\.test\S+ .*tls=encrypt.*status=sent/u);

  await stopPart("smtp-access");
  await expireMail(later.queueId);
  await sleep(3000);
  expect(await queuedMail(later.queueId), "without smtp-access, the bounce waits").toBeDefined();
  expect(await receivedMails("outside-mail", later.sender)).toHaveLength(0);
  await startPart("smtp-access");
  await expectAfterRetry("outside-mail", later.sender);
  await expectBounce(later, /\S/u);

  // Only the two bounces arrived at an outside server. The other messages reach their next hop when it is known again.
  expect(await receivedMails("outside-mail", domain)).toHaveLength(2);
  await startServer("next-hop-2");
  await startPart("config-read");
  await expectAfterRetry("next-hop-2", domain, 2);
});

test("a message that the next hop rejects for good goes back to its sender (FR-047)", async () => {
  const domain = newDomain();
  void await api.apply(domain, faulty);
  await rejectRecipients("next-hop-2", true);
  const sent = await sendAccepted(domain);
  await expectBounce(sent, /\b550\b/u);
  // At once: the message did not wait before.
  expect(await deliveriesTo(`user@${domain}`)).not.toContain("status=deferred");
  expect(await receivedMails("next-hop-2", sent.id)).toHaveLength(0);
});

test("a message that waited too long goes back to its sender (FR-045, FR-047)", async () => {
  const domain = newDomain();
  void await api.apply(domain, faulty);
  await stopServer("next-hop-2");
  const sent = await sendAccepted(domain);
  void await waitForDelay(sent.queueId);
  await expireMail(sent.queueId);
  await expectBounce(sent, /\S/u);
});

test("a message without a sender address gets no bounce, only a log line (FR-047)", async () => {
  const domain = newDomain();
  void await api.apply(domain, faulty);
  await rejectRecipients("next-hop-2", true);
  const sent = await sendAccepted(domain, "");
  const lines = async (): Promise<string[]> => (await textLines("mta-in")).filter((line) => line.includes(sent.queueId));
  await expect.poll(async () => (await lines()).join("\n"), { timeout: 15_000 }).toMatch(/: removed$/mu);
  const log = (await lines()).join("\n");
  expect(log).toMatch(new RegExp(`to=<user@${domain}>.*status=bounced .*\\b550\\b`, "u"));
  expect(log, "no new message for this failure").not.toMatch(/notification/iu);
  expect(await receivedMails("outside-mail", sent.id)).toHaveLength(0);
});

test("a next hop without encryption gets no mail (FR-058)", async () => {
  const domain = newDomain();
  void await api.apply(domain, plain);
  const sent = await sendAccepted(domain);
  // In a bounce, the sentence can continue on the next line.
  const reason = /TLS\s+is\s+required,\s+but\s+was\s+not\s+offered/u;
  expect(await waitForDelay(sent.queueId)).toMatch(reason);
  const log = (await textLines("mta-in")).filter((line) => line.includes(sent.queueId));
  expect(log.join("\n")).toMatch(reason);
  // The message waits as for a next hop that is down, and the time in the queue ends in the same way.
  await expireMail(sent.queueId);
  await expectBounce(sent, reason);
  expect(await receivedMails("next-hop-plain", sent.id)).toHaveLength(0);
});

// The next hop refuses the encryption here, not the message (research.md, R23, "Permanent errors").
test("mail waits if the next hop refuses to start the encryption (FR-058, FR-045)", async () => {
  void await Promise.all([501, 502, 554].map(async (code) => {
    const domain = newDomain();
    void await api.apply(domain, { nextHop: `next-hop-limited.f2.test:2${code}`, spamLevel: 5 });
    const sent = await sendAccepted(domain);
    const reason = new RegExp(`TLS is required, but host \\S+ refused to start TLS: ${code} `, "u");
    expect(await waitForDelay(sent.queueId)).toMatch(reason);
    const log = await deliveriesTo(`user@${domain}`);
    expect(log).toMatch(/dsn=4\.\d+\.\d+, status=deferred /u);
    expect(log).not.toContain("status=bounced");
    expect(await receivedMails("outside-mail", sent.sender)).toHaveLength(0);
  }));
});

test("a sender cannot switch off the encryption to a next hop (FR-058)", async () => {
  const [domain, encrypted] = [newDomain(), newDomain()];
  void await Promise.all([api.apply(domain, plain), api.apply(encrypted, working)]);
  // RFC 8689: with this header, a sender asks to send the message also without encryption.
  const [sent, control] = await Promise.all([domain, encrypted].map(async (to) => await sendAccepted(to, undefined, "TLS-Required: no\r\n")));
  void await waitForDelay(sent?.queueId ?? "");
  expect(await deliveriesTo(`user@${domain}`)).toMatch(/dsn=4\.7\.4, status=deferred .*TLS is required, but was not offered/u);
  await expectReceived("next-hop-1", control?.id ?? "");
  expect(await deliveriesTo(`user@${encrypted}`)).toMatch(/tls=encrypt.*status=sent/u);
});
