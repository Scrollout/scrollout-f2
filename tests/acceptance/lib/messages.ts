import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";

/** The files in messages/. Their scores belong to the version of Rspamd. */
export const messageNames = ["clean", "low", "high", "gtube"] as const;
export type MessageName = (typeof messageNames)[number];

export interface TestMessage {
  /** This text is only in this message, so a test finds it at the receiving server. */
  readonly id: string;
  /** Complete message, lines with CRLF. */
  readonly text: string;
}

/** Fills in a test message for one recipient. */
export async function testMessage(name: MessageName, recipient: string): Promise<TestMessage> {
  const id = randomUUID();
  const template = await readFile(new URL(`../messages/${name}.eml`, import.meta.url), "utf8");
  const values = { recipient, id, date: new Date().toUTCString().replace("GMT", "+0000") };
  let text = template.replaceAll("\n", "\r\n");
  for (const [key, value] of Object.entries(values)) {
    text = text.replaceAll(`{{${key}}}`, () => value);
  }
  return { id, text };
}
