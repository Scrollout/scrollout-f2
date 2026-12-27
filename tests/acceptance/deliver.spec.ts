import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";
import { rawMail, receivedMails, sendMail, type NextHop } from "./lib/mail.ts";
import { administratorApi } from "./lib/settings-api.ts";

/** Each run has its own domains, so a second run does not see the first one. */
const run = randomUUID().slice(0, 8);
const domainA = `a-${run}.example`;
const domainB = `b-${run}.example`;

function cleanMessage(recipient: string, subject: string, headers: readonly string[] = []): string {
  return [
    ...headers,
    "From: Sender <sender@outside.example>",
    `To: <${recipient}>`,
    `Subject: ${subject}`,
    `Date: ${new Date().toUTCString().replace("GMT", "+0000")}`,
    `Message-ID: <${randomUUID()}@outside.example>`,
    "MIME-Version: 1.0",
    "Content-Type: text/plain; charset=utf-8",
    "",
    "Hello, the meeting starts at ten.",
    "",
  ].join("\r\n");
}

async function waitForMail(server: NextHop, subject: string): Promise<string> {
  await expect.poll(async () => (await receivedMails(server, subject)).length, { timeout: 15_000 }).toBe(1);
  const [mail] = await receivedMails(server, subject);
  return await rawMail(server, mail?.ID ?? "");
}

test.beforeAll(async () => {
  test.setTimeout(90_000);
  const api = await administratorApi();
  await api.apply(domainA, { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 });
  await api.apply(domainB, { nextHop: "next-hop-2.f2.test:1025", spamLevel: 5 });
});

test("clean mail reaches the next hop of its domain (1.2, FR-033)", async () => {
  const subject = `clean ${randomUUID()}`;
  const recipient = `user@${domainA}`;
  const forged = ["X-F2-Revision: 1"];
  const result = await sendMail({
    from: "sender@outside.example",
    recipients: [recipient],
    message: cleanMessage(recipient, subject, forged),
  });
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  const received = await waitForMail("next-hop-1", subject);
  expect(received).toContain("Hello, the meeting starts at ten.");
  // Neither the internal header nor the one of the sender.
  expect(received.toLowerCase()).not.toContain("x-f2-revision");
  // The gateway knows the address of the client, not of its own proxy.
  expect(received).toContain("[172.30.25.41]");
  expect(await receivedMails("next-hop-2", subject)).toHaveLength(0);
});

test("the domain name can have upper case (FR-034)", async () => {
  const subject = `upper ${randomUUID()}`;
  const recipient = `user@${domainB.toUpperCase()}`;
  const result = await sendMail({
    from: "sender@outside.example",
    recipients: [recipient],
    message: cleanMessage(recipient, subject),
  });
  expect(result.recipients).toEqual([expect.stringMatching(/^250 2\.1\.5 /u)]);
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  await waitForMail("next-hop-2", subject);
});

test("a domain that was refused before gets mail after its change is applied (FR-033)", async () => {
  test.setTimeout(90_000);
  const domain = `late-${run}.example`;
  const recipient = `user@${domain}`;
  const subject = `late ${randomUUID()}`;
  const mail = { from: "sender@outside.example", recipients: [recipient], message: cleanMessage(recipient, subject) };
  const refused = await sendMail(mail);
  expect(refused.recipients).toEqual([expect.stringMatching(/^550 5\.7\.1 /u)]);
  const api = await administratorApi();
  await api.apply(domain, { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 });
  // The same sender and recipient: Postfix must not answer from memory.
  const result = await sendMail(mail);
  expect(result.recipients).toEqual([expect.stringMatching(/^250 2\.1\.5 /u)]);
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  await waitForMail("next-hop-1", subject);
});

test("no address form opens the relay (1.3, SC-005)", async () => {
  const recipients = [
    `user%other.example@${domainA}`,
    `other.example!user@${domainA}`,
    `"user@other.example"@${domainA}`,
    `@${domainA}:user@other.example`,
    "user@[192.0.2.1]",
    `user@sub.${domainA}`,
    "user@other.example",
    "user",
  ];
  for (const recipient of recipients) {
    // A session for each one: a refused recipient never changes the answer for the next one.
    // oxlint-disable-next-line no-await-in-loop -- one session after the other stays below the limit of connections.
    const result = await sendMail({ from: "sender@outside.example", recipients: [recipient], message: "x\r\n" });
    expect.soft(result.recipients, recipient).toEqual([expect.stringMatching(/^550 5\.7\.1 .*Relay access denied/u)]);
    expect.soft(result.data, recipient).toBeUndefined();
  }
});

test("encryption is an offer (FR-048, Q-29)", async () => {
  const recipient = `user@${domainA}`;
  const [plain, encrypted] = await Promise.all(
    [undefined, {}].map(async (startTls) => {
      const subject = `tls ${randomUUID()}`;
      const result = await sendMail({
        from: "sender@outside.example",
        recipients: [recipient],
        message: cleanMessage(recipient, subject),
        ...(startTls === undefined ? {} : { startTls }),
      });
      await waitForMail("next-hop-1", subject);
      return result;
    }),
  );
  expect(plain?.ehlo).toContain("STARTTLS");
  expect(plain?.data).toMatch(/^250 2\.0\.0 /u);
  expect(encrypted?.tls).toMatch(/^TLSv1\.3 /u);
  expect(encrypted?.data).toMatch(/^250 2\.0\.0 /u);
});
