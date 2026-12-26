import { randomUUID } from "node:crypto";
import { expect } from "@playwright/test";
import { receivedMails, sendMail, type NextHop } from "./mail.ts";

/** Sends a clean message to a domain and waits until the server receives it. */
export async function expectDelivery(domain: string, server: NextHop): Promise<void> {
  const subject = `clean ${randomUUID()}`;
  const recipient = `user@${domain}`;
  const message = [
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
  const result = await sendMail({ from: "sender@outside.example", recipients: [recipient], message });
  expect(result.data).toMatch(/^250 2\.0\.0 /u);
  await expect.poll(async () => (await receivedMails(server, subject)).length, { timeout: 15_000 }).toBe(1);
}
