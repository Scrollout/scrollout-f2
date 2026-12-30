// oxlint-disable max-lines -- one part of the acceptance tests is one file.
import { randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { expect, test } from "@playwright/test";
import { textLines } from "./lib/logs.ts";
import { rawMail, receivedMails, sendMail, sendMails, type NextHop } from "./lib/mail.ts";
import { queueId } from "./lib/queue.ts";
import { administratorApi } from "./lib/settings-api.ts";
import { system } from "./lib/system.ts";

const badSyntax = /^501 5\.1\.3 /u;
const denied = /^550 5\.7\.1 .*Relay access denied$/u;
const recipientAccepted = /^250 2\.1\.5 /u;

/** By default, Postfix accepts this address before all restrictions. */
const doubleBounces = [
  `double-bounce@${system.mailName}`,
  String.raw`"double\-bounce"@${system.mailName.toUpperCase()}`,
  `@x.example:double-bounce@${system.mailName}`,
];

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
  void await api.apply(domainA, { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 });
  void await api.apply(domainB, { nextHop: "next-hop-2.f2.test:1025", spamLevel: 5 });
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
  void await waitForMail("next-hop-2", subject);
});

test("a domain that was rejected before gets mail after its change is applied (FR-033)", async () => {
  test.setTimeout(90_000);
  const domain = `late-${run}.example`;
  const recipient = `user@${domain}`;
  const subject = `late ${randomUUID()}`;
  const mail = { from: "sender@outside.example", recipients: [recipient], message: cleanMessage(recipient, subject) };
  const rejected = await sendMail(mail);
  expect(rejected.recipients).toEqual([expect.stringMatching(/^550 5\.7\.1 /u)]);
  const api = await administratorApi();
  void await api.apply(domain, { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 });
  // The same sender and recipient: Postfix must not answer from memory.
  const result = await sendMail(mail);
  expect(result.recipients).toEqual([expect.stringMatching(/^250 2\.1\.5 /u)]);
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  void await waitForMail("next-hop-1", subject);
});

test("an open session uses a change as soon as it is applied (US1/AC2, FR-033)", async () => {
  test.setTimeout(90_000);
  const domain = `open-${run}.example`;
  const recipient = `user@${domain}`;
  const subject = `open ${randomUUID()}`;
  const api = await administratorApi();
  const session = sendMail({ from: "sender@outside.example", recipients: [recipient], message: cleanMessage(recipient, subject), repeatAfter: 20_000 });
  // The client needs a moment to start. The times below prove the order.
  await sleep(3000);
  const start = Date.now();
  void await api.apply(domain, { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 });
  const end = Date.now();
  const result = await session;
  expect(result.firstTry?.recipientsAt, "the first try came before the change").toBeLessThan(start);
  expect(result.startAt, "the second try came after the change").toBeGreaterThan(end);
  expect(result.firstTry?.recipients).toEqual([expect.stringMatching(denied)]);
  expect(result.recipients).toEqual([expect.stringMatching(recipientAccepted)]);
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  void await waitForMail("next-hop-1", subject);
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
    "-user@other.example",
    "user",
    `@${domainA},@${domainB}:user@other.example`,
    ...doubleBounces,
  ];
  for (const recipient of recipients) {
    // A session for each one: a rejected recipient never changes the answer for the next one.
    // oxlint-disable-next-line no-await-in-loop -- one session after the other stays below the limit of connections.
    const result = await sendMail({ from: "sender@outside.example", recipients: [recipient], message: "x\r\n" });
    expect.soft(result.recipients, recipient).toEqual([expect.stringMatching(/^550 5\.7\.1 .*Relay access denied/u)]);
    expect.soft(result.data, recipient).toBeUndefined();
  }
});

test("the address of Postfix for its own checks changes nothing for a hosted recipient (1.3, FR-034, SC-005)", async () => {
  const recipient = `user@${domainA}`;
  const subject = `double bounce ${randomUUID()}`;
  const result = await sendMail({
    from: "sender@outside.example",
    recipients: [recipient, ...doubleBounces, `double-bounce@${domainA}`],
    message: cleanMessage(recipient, subject),
  });
  expect(result.recipients).toEqual([
    expect.stringMatching(recipientAccepted),
    ...doubleBounces.map((): unknown => expect.stringMatching(denied)),
    expect.stringMatching(recipientAccepted),
  ]);
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  void await waitForMail("next-hop-1", subject);
});

function rcpt(address: string): string {
  return `RCPT TO:${address}`;
}

/** Sends each `RCPT` command in its own session, and gives the reply for each one. */
async function repliesTo(commands: readonly string[]): Promise<Record<string, string | undefined>> {
  const from = "sender@outside.example";
  const results = await sendMails(commands.map((command) => ({ from, recipients: [], recipientCommands: [command] })));
  return Object.fromEntries(commands.map((command, index) => [command, results[index]?.recipients[0]]));
}

function each(commands: readonly string[], reply: RegExp): Record<string, unknown> {
  return Object.fromEntries(commands.map((command) => [command, expect.stringMatching(reply)]));
}

test("postmaster without a domain is rejected at once (1.3, FR-034, SC-005)", async () => {
  const forms = [
    "<postmaster>",
    "<Postmaster>",
    '<"postmaster">',
    String.raw`<"post\master">`,
    "postmaster",
    "< postmaster >",
    "<@x.example:postmaster>",
    `<@${domainA}:postmaster>`,
    "<@x.example,@y.example:postmaster>",
  ].map((form) => rcpt(form));
  // Postfix ignores white space before a command.
  void forms.push(` ${rcpt("<postmaster>")}`, `\f${rcpt("<postmaster>")}`);
  // Postfix takes the inner address, or an address of a group.
  const nested = ["<foo <postmaster>>", '<foo <"postmaster">>', "<postmaster <postmaster>>", "postmaster@:;postmaster", "postmaster>"].map((form) => rcpt(form));
  expect(await repliesTo([...forms, ...nested])).toEqual({ ...each(forms, denied), ...each(nested, badSyntax) });
  // A hosted recipient next to it changes nothing.
  const hosted = rcpt(`<user@${domainA}>`);
  const mixed = await sendMail({ from: "sender@outside.example", recipients: [], recipientCommands: [hosted, ...forms, ...nested, hosted] });
  expect(mixed.recipients).toEqual([
    expect.stringMatching(recipientAccepted),
    ...forms.map((): unknown => expect.stringMatching(denied)),
    ...nested.map((): unknown => expect.stringMatching(badSyntax)),
    expect.stringMatching(recipientAccepted),
  ]);
  const usual = [`<postmaster@${domainA}>`, `<Postmaster@${domainA}>`].map((address) => rcpt(address));
  expect(await repliesTo(usual)).toEqual(each(usual, recipientAccepted));
});

test("a local part that breaks RFC 5321 gets a final reply (FR-033, edge case)", async () => {
  // Each character is one byte. The second one with an accent is UTF-8.
  const wrong = [
    "first..last",
    "last.",
    ".first",
    String.raw`john\ doe`,
    "\u00E9",
    "\u00C3\u00A9",
    '"\u00E9"',
    '"a"."b"',
    '"a\tb"',
    "a(comment)",
    "(comment)postmaster",
    "user ",
    "foo user",
    "",
  ].map((localPart) => rcpt(`<${localPart}@${domainA}>`));
  void wrong.push(
    rcpt("<(comment)postmaster>"),
    rcpt("<postmaster(comment)>"),
    rcpt(`<user@${domainA}(comment)>`),
    rcpt(`<foo <user@${domainA}>>`),
    rcpt(`<foo <first..last@${domainA}>>`),
    rcpt(`<@x.example,@y.example:first..last@${domainA}>`),
    // The complete address in quotes is a local part without a domain.
    rcpt(`<"user@${domainA}">`),
    rcpt('<"user">'),
    `\f${rcpt(`<first..last@${domainA}>`)}`,
    // A `>` without a `<`.
    rcpt(`user@${domainA}>`),
    rcpt(`user@${domainA}> SIZE=5`),
    rcpt(`"a>b"@${domainA}>`),
    rcpt(`@x.example:user@${domainA}>`),
  );
  expect(await repliesTo(wrong)).toEqual(each(wrong, badSyntax));
});

test("a local part in quotes or with special characters reaches the next hop (FR-033, edge case)", async () => {
  const localParts = ["-user", '"first..last"', '"last."', '"john doe"', String.raw`"a\"b"`, "o'neil+tag.x_y", "#$&'*+/=?^_`{|}~-"];
  const subject = `local parts ${randomUUID()}`;
  const commands = [
    ...localParts.map((localPart) => `<${localPart}@${domainA}>`),
    `user@${domainA}`,
    `"a>b"@${domainA}`,
    `<"a>b"@${domainA}>`,
    ` <user@${domainA}>`,
    `<@x.example,@y.example:user@${domainA}>`,
  ];
  const result = await sendMail({
    from: "-news@outside.example",
    recipients: [],
    recipientCommands: commands.map((address) => rcpt(address)),
    message: cleanMessage(`user@${domainA}`, subject),
  });
  expect(result.recipients).toEqual(commands.map((): unknown => expect.stringMatching(recipientAccepted)));
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  void await waitForMail("next-hop-1", subject);
});

test("a route has no effect, also before a local part with angle brackets (FR-033, edge case)", async () => {
  // Each recipient is alone in its message: next to another one, the filter could find that one.
  for (const localPart of ["user", '"a>b"', '"a<b"', String.raw`"a\"b>c"`]) {
    const address = `${localPart}@${domainA}`;
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    const result = await sendMail({
      from: "news@outside.example",
      recipients: [],
      recipientCommands: [rcpt(`<@x.example,@y.example:${address}>`)],
      message: cleanMessage(`user@${domainA}`, `route ${randomUUID()}`),
    });
    expect(result.recipients, localPart).toEqual([expect.stringMatching(recipientAccepted)]);
    const id = queueId(result.data);
    // The test server refuses a `<` or `>` in an address, so only the log shows that it got the correct one.
    const deliveries = async (): Promise<string> => (await textLines("mta-in")).filter((line) => line.includes(`${id}: to=`)).join("\n");
    // oxlint-disable-next-line no-await-in-loop -- as above.
    await expect.poll(deliveries, { message: localPart, timeout: 15_000 }).toContain(`to=<${address}>, relay=next-hop-1.f2.test`);
  }
});

test("the gateway sends no report about a success (Bounces)", async () => {
  const sender = `${randomUUID()}@outside.example`;
  const address = `user@${domainA}`;
  const subject = `report ${randomUUID()}`;
  const mail = { from: sender, recipients: [], message: cleanMessage(address, subject) };
  const asked = await sendMail({ ...mail, recipientCommands: [`RCPT TO:<${address}> NOTIFY=SUCCESS`] });
  expect.soft(asked.ehlo).not.toMatch(/^250[- ]DSN$/mu);
  expect.soft(asked.recipients).toEqual([expect.stringMatching(/^501 5\.7\.1 /u)]);
  expect.soft(asked.data).toBeUndefined();
  // The same message without this wish arrives, and then a report would be there too.
  const usual = await sendMail({ ...mail, recipientCommands: [`RCPT TO:<${address}>`] });
  expect(usual.data).toMatch(/^250 2\.0\.0 /u);
  await expect.poll(async () => (await receivedMails("next-hop-1", subject)).length, { timeout: 15_000 }).toBeGreaterThan(0);
  await sleep(2000);
  expect(await receivedMails("outside-mail", sender)).toHaveLength(0);
});

test("the gateway does not offer ETRN, and refuses it with an enhanced status code (FR-043)", async () => {
  const commands = ["ETRN", "ETRN other.example", "ETRN @", `ETRN ${domainA}`, " etrn other.example"];
  const result = await sendMail({ from: "sender@outside.example", recipients: [], commands });
  expect.soft(result.ehlo).not.toMatch(/^250[- ]ETRN$/mu);
  expect(result.commands).toEqual(commands.map((): unknown => expect.stringMatching(/^500 5\.5\.2 /u)));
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
      void await waitForMail("next-hop-1", subject);
      return result;
    }),
  );
  expect(plain?.ehlo).toContain("STARTTLS");
  expect(plain?.data).toMatch(/^250 2\.0\.0 /u);
  expect(encrypted?.tls).toMatch(/^TLSv1\.3 /u);
  expect(encrypted?.data).toMatch(/^250 2\.0\.0 /u);
});
