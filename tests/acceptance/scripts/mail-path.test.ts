import assert from "node:assert/strict";
import { test } from "node:test";
import { type Level, repliesTo } from "../filter-check/mail-path.ts";
import { connectOnlyTo, type Replies, SmtpServer, withServer } from "./smtp-server.ts";

const message = { name: "notes", text: "Subject: notes\r\n\r\nHello\r\n", levels: [1, 5, 10] } as const;

/** The server speaks only after the line of the proxy, as Postfix does. */
function mailPath(replies: Replies): SmtpServer {
  return new SmtpServer({ PROXY: "220 test", ".": "250 2.0.0 queued", ...replies }, { greeting: "" });
}

async function repliesOf(server: SmtpServer): Promise<[Level, string][]> {
  return await withServer(server, async (port) => {
    connectOnlyTo(port);
    return [...await repliesTo(message)];
  });
}

void test("each level has its own recipient, and a refused recipient gets no message", async () => {
  const server = mailPath({ "RCPT TO:<user@level-5.example>": "450 4.3.0 later" });
  assert.deepEqual(await repliesOf(server), [[1, "250 2.0.0 queued"], [5, "450 4.3.0 later"], [10, "250 2.0.0 queued"]]);
  assert.match(server.lines[0] ?? "", /^PROXY TCP4 203\.0\.113\.9 /u);
  const delivered = ["DATA", "Subject: notes", "", "Hello", "."];
  const start = "MAIL FROM:<sender@outside.example>";
  assert.deepEqual(server.lines.slice(2), [
    start, "RCPT TO:<user@level-1.example>", ...delivered, start, "RCPT TO:<user@level-5.example>", start, "RCPT TO:<user@level-10.example>", ...delivered,
  ]);
});

void test("after the end of the session, the other levels have the reason", async () => {
  const closed = mailPath({ "RCPT TO:<user@level-5.example>": "421 4.3.0 bye" });
  assert.deepEqual(await repliesOf(closed), [[1, "250 2.0.0 queued"], [5, "421 4.3.0 bye"], [10, "421 4.3.0 bye"]]);
  const refused = "Error: EHLO client.outside.example: 500 what";
  assert.deepEqual(await repliesOf(mailPath({ EHLO: "500 what" })), [[1, refused], [5, refused], [10, refused]]);
});
