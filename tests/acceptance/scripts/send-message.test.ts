import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { test } from "node:test";
import { type Replies, SmtpServer, withServer } from "./smtp-server.ts";

interface Ended {
  readonly code: number;
  readonly output: string;
  readonly errors: string;
}

/** Runs lib/send-message.ts as "make send" does, but each connection goes to a server with these replies. */
async function sendByHand(server: SmtpServer, recipient: string, name: string): Promise<Ended> {
  const [servers, program] = ["./smtp-server.ts", "../lib/send-message.ts"].map((file) => JSON.stringify(new URL(file, import.meta.url).href));
  return await withServer(server, async (port) => {
    const start = `import { connectOnlyTo } from ${servers}; connectOnlyTo(${port}); await import(${program});`;
    const { promise, resolve } = Promise.withResolvers<Ended>();
    void execFile(process.execPath, ["--input-type=module", "--eval", start, "send-message.ts", recipient, name], (error, output, errors) => {
      resolve({ code: Number(error?.code ?? 0), output, errors });
    });
    return await promise;
  });
}

const replies: Replies = { MAIL: "250 2.1.0 sender", RCPT: "250 2.1.5 recipient", ".": "250 2.0.0 queued" };

void test("the program sends the message, and prints each reply", async () => {
  const server = new SmtpServer(replies);
  assert.deepEqual(await sendByHand(server, "b@one.example", "clean"), { code: 0, output: "MAIL  250 2.1.0 sender\nRCPT  250 2.1.5 recipient\nDATA  250 2.0.0 queued\n", errors: "" });
  assert.ok(server.lines.includes("RCPT TO:<b@one.example>"));
  assert.ok(server.lines.includes("To: <b@one.example>") || server.lines.some((line) => line.startsWith("To: ") && line.includes("b@one.example")));
});

void test("a refusal is a result", async () => {
  const server = new SmtpServer({ ...replies, RCPT: "550 5.7.1 denied" });
  assert.deepEqual(await sendByHand(server, "b@one.example", "clean"), { code: 0, output: "MAIL  250 2.1.0 sender\nRCPT  550 5.7.1 denied\n", errors: "" });
});

void test("the program prints why the server ended the session", async () => {
  const server = new SmtpServer({ ...replies, RCPT: "421 4.3.0 bye" });
  assert.deepEqual(await sendByHand(server, "b@one.example", "clean"), { code: 0, output: "MAIL  250 2.1.0 sender\nRCPT  \nEND   421 4.3.0 bye\n", errors: "" });
});

void test("a broken session is an error of the program", async () => {
  const server = new SmtpServer({ ...replies, RCPT: "" });
  assert.deepEqual(await sendByHand(server, "b@one.example", "clean"), {
    code: 1, output: "MAIL  250 2.1.0 sender\nRCPT  \n", errors: "The session ended with an error: connection closed\n",
  });
});

void test("without a recipient or a known message, the program sends nothing, and says how to use it", async () => {
  for (const [recipient, name] of [["", "clean"], ["b@one.example", "other"]] as const) {
    const server = new SmtpServer(replies);
    // oxlint-disable-next-line no-await-in-loop -- one program after the other.
    assert.deepEqual(await sendByHand(server, recipient, name), { code: 2, output: "", errors: "Usage: make send TO=<address> MESSAGE=<clean|low|high|gtube>\n" });
    assert.deepEqual(server.lines, []);
  }
});
