import assert from "node:assert/strict";
import { test } from "node:test";
import { send, type SmtpRequest, type SmtpResult, type TlsOffer } from "../lib/smtp-client.ts";
import { type Replies, SmtpServer, withServer } from "./smtp-server.ts";

const message = "Subject: notes\r\n\r\nHello\r\n.\r\n..end";

/** The result of a session, without its times. */
function withoutTimes(result: SmtpResult): Partial<SmtpResult> {
  const { startAt: _start, recipientsAt: _recipients, dataAt: _data, ...replies } = result;
  return replies;
}

/** Sends the message to this server. */
async function sendTo(server: SmtpServer, request: Partial<SmtpRequest> = {}): Promise<Partial<SmtpResult>> {
  return await withServer(server, async (port) =>
    withoutTimes(await send({ host: "127.0.0.1", port, from: "a@outside.example", recipients: ["b@one.example"], message, timeout: 10_000, ...request })));
}

void test("the client gives each reply, and a line that starts with a dot arrives with a second one", async () => {
  const server = new SmtpServer({ "RCPT TO:<c@one.example>": "550 5.1.1 unknown", ".": "250 2.0.0 queued" });
  const result = await sendTo(server, { recipients: ["b@one.example", "c@one.example"] });
  assert.deepEqual(result, { greeting: "220 test", ehlo: "250 ok", commands: [], mail: "250 ok", recipients: ["250 ok", "550 5.1.1 unknown"], data: "250 2.0.0 queued" });
  assert.deepEqual(server.lines, [
    "EHLO client.outside.example", "MAIL FROM:<a@outside.example>", "RCPT TO:<b@one.example>", "RCPT TO:<c@one.example>", "DATA",
    "Subject: notes", "", "Hello", "..", "...end", ".", "QUIT",
  ]);
});

void test("without an accepted recipient, the client sends no message", async () => {
  const server = new SmtpServer({ RCPT: "550 5.1.1 unknown" });
  const result = await sendTo(server);
  assert.deepEqual(result.recipients, ["550 5.1.1 unknown"]);
  assert.equal(result.data, undefined);
  assert.equal(result.error, undefined);
  assert.equal(server.lines.at(-1), "QUIT");
});

void test("the client sends commands, other forms of a recipient, a size, and the same message again", async () => {
  const server = new SmtpServer({ NOOP: "250 noop", DATA: "451 4.3.0 later" });
  const result = await sendTo(server, { commands: ["NOOP"], recipientCommands: ["RCPT TO:<\u00E4@one.example>"], announcedSize: 7, pause: 1, repeatAfter: 1 });
  const once = { mail: "250 ok", recipients: ["250 ok", "250 ok"], data: "451 4.3.0 later" };
  const { firstTry, ...second } = result;
  assert.deepEqual(second, { greeting: "220 test", ehlo: "250 ok", commands: ["250 noop"], ...once });
  assert.partialDeepStrictEqual(firstTry, once);
  const transaction = ["MAIL FROM:<a@outside.example> SIZE=7", "RCPT TO:<b@one.example>", "RCPT TO:<\u00E4@one.example>", "DATA"];
  assert.deepEqual(server.lines, ["EHLO client.outside.example", "NOOP", ...transaction, "RSET", ...transaction, "QUIT"]);
});

const endings: Readonly<Record<string, readonly [Replies, Partial<SmtpResult>]>> = {
  "the reply 421": [{ MAIL: "421 4.3.0 bye" }, { shutDown: "421 4.3.0 bye" }],
  "the end of the connection": [{ MAIL: "" }, { error: "connection closed" }],
  "no reply": [{ MAIL: null }, { error: "no reply in time" }],
  "a wrong reply to the last command": [{ QUIT: "500 what" }, { mail: "250 ok", recipients: ["250 ok"], data: "250 ok", error: "QUIT: 500 what" }],
};
for (const [name, [replies, wanted]] of Object.entries(endings)) {
  void test(`the result names ${name}, and has all earlier replies`, async () => {
    // Only a missing reply needs a short time limit.
    const result = await sendTo(new SmtpServer(replies), replies["MAIL"] === null ? { timeout: 500 } : {});
    assert.deepEqual(result, { greeting: "220 test", ehlo: "250 ok", commands: [], mail: "", recipients: [], ...wanted });
  });
}

const offers: Readonly<Record<string, readonly [TlsOffer, string]>> = {
  "the default offer": [{}, "TLSv1.3 X25519"],
  "only P-384": [{ groups: "P-384" }, "TLSv1.3 secp384r1"],
  "only TLS 1.2": [{ version: "TLSv1.2" }, "TLSv1.2 X25519"],
};
for (const [name, [startTls, tls]] of Object.entries(offers)) {
  void test(`with ${name}, the session goes on with ${tls}`, async () => {
    const server = new SmtpServer({}, { groups: "X25519:P-384" });
    const result = await sendTo(server, { startTls });
    assert.equal(result.tls, tls);
    assert.equal(result.data, "250 ok");
    assert.deepEqual(server.lines.slice(0, 4), ["EHLO client.outside.example", "STARTTLS", "EHLO client.outside.example", "MAIL FROM:<a@outside.example>"]);
  });
}

void test("if the server refuses the key exchange, the result has the fault, and no mail", async () => {
  const server = new SmtpServer({}, { groups: "X25519" });
  const result = await sendTo(server, { startTls: { groups: "P-256" } });
  assert.match(result.error ?? "", /handshake failure/u);
  assert.equal(result.tls, undefined);
  assert.equal(result.mail, "");
  assert.equal(server.lines.at(-1), "STARTTLS");
});
