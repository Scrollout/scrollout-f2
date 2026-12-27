import { expect } from "@playwright/test";
import { receivedMails, sendMail, type NextHop } from "./mail.ts";
import { testMessage } from "./messages.ts";

/** Sends a clean message to a domain and waits until the server receives it. */
export async function expectDelivery(domain: string, server: NextHop): Promise<void> {
  const recipient = `user@${domain}`;
  const { id, text } = await testMessage("clean", recipient);
  const result = await sendMail({ from: "sender@outside.example", recipients: [recipient], message: text });
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  await expectReceived(server, id);
}

/** Waits until a server has received the message with this text once. */
export async function expectReceived(server: NextHop, id: string): Promise<void> {
  await expect.poll(async () => (await receivedMails(server, id)).length, { timeout: 15_000 }).toBe(1);
}
