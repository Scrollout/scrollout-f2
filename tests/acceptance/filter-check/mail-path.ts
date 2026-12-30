import { connect } from "node:net";
import { setTimeout as sleep } from "node:timers/promises";
import { Backoff } from "../../../admin-ui/static/wait.js";
import { accepted } from "../lib/reply-texts.ts";
import { sendMessage, Session } from "../lib/smtp-client.ts";

export type Level = 1 | 5 | 10;

export interface Message {
  readonly name: string;
  /** Complete message, lines with CRLF, one character for each byte. */
  readonly text: string;
  readonly levels: readonly Level[];
}

const recipientOf = (level: Level): string => `user@level-${level}.example`;

/** The replies to one message, one level after the other in the same session. */
export async function repliesTo(message: Message): Promise<Map<Level, string>> {
  const replies = new Map<Level, string>();
  const session = new Session(connect(25, "mta-in"), 60_000);
  try {
    // Postfix gets the address of the client from the proxy in front of it.
    await session.expect("PROXY TCP4 203.0.113.9 192.0.2.25 40000 25", "220");
    await session.expect("EHLO client.outside.example", "250");
    for (const level of message.levels) {
      // oxlint-disable no-await-in-loop -- SMTP sends one command after the other.
      await session.expect("MAIL FROM:<sender@outside.example>", "250");
      const recipient = await session.command(`RCPT TO:<${recipientOf(level)}>`);
      void replies.set(level, recipient.startsWith("2") ? await sendMessage(session, message.text) : recipient);
      // oxlint-enable no-await-in-loop
    }
  } catch (error) {
    for (const level of message.levels) {
      if (!replies.has(level)) {
        void replies.set(level, session.shutDown ?? String(error));
      }
    }
  } finally {
    session.close();
  }
  return replies;
}

/** The programs of the mail path start at the same time as this check. */
export async function waitForMailPath(): Promise<void> {
  const probe: Message = { name: "probe", text: "Subject: probe\r\n\r\nHello\r\n", levels: [10] };
  const waits = new Backoff(250, 2000);
  for (let attempt = 0; attempt < 60; attempt += 1) {
    // oxlint-disable no-await-in-loop -- one try after the other.
    const reply = (await repliesTo(probe)).get(10) ?? "";
    if (accepted.test(reply)) {
      return;
    }
    await sleep(waits.next());
    // oxlint-enable no-await-in-loop
  }
  throw new Error("the mail path did not start");
}
