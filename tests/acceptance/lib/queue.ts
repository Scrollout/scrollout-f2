import { expect } from "@playwright/test";
import { receivedMails, type NextHop } from "./mail.ts";
import { retryWaits } from "./retry-waits.ts";
import { kubectl } from "./system.ts";

/** One message in the queue of Postfix. Format: postqueue(1), option `-j`. */
export interface QueuedMail {
  readonly queue_name: string;
  readonly queue_id: string;
  readonly recipients: readonly { readonly address: string; readonly delay_reason?: string }[];
}

async function inMailServer(command: readonly string[]): Promise<string> {
  return await kubectl(["exec", "mta-in-0", "--", ...command]);
}

/** The ID that Postfix gives with `250`. */
export function queueId(reply: string | undefined): string {
  const id = /^250 2\.0\.0 .*queued as (\w+)/u.exec(reply ?? "")?.[1];
  if (id === undefined) {
    throw new Error(`the message is not in the queue: ${reply ?? "no reply"}`);
  }
  return id;
}

async function allMail(): Promise<QueuedMail[]> {
  const lines = (await inMailServer(["postqueue", "-j"])).split("\n").filter((line) => line !== "");
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- postqueue(1) names these fields.
  return lines.map((line) => JSON.parse(line) as QueuedMail);
}

export async function queuedMail(id: string): Promise<QueuedMail | undefined> {
  return (await allMail()).find((mail) => mail.queue_id === id);
}

/** Waits until the first attempt has failed, and gives its reason. */
export async function waitForDelay(id: string): Promise<string> {
  let reason = "";
  await expect
    .poll(async () => {
      const mail = await queuedMail(id);
      reason = mail?.recipients[0]?.delay_reason ?? "";
      return mail?.queue_name;
    }, { message: `${id} waits for its next attempt`, timeout: 60_000 })
    .toBe("deferred");
  return reason;
}

/**
 * Starts the next attempt for each waiting message. Without it, a test waits up to 10 minutes for this.
 * `postqueue -f` needs the service for local mail, which this mail server does not have.
 */
export async function flushQueue(): Promise<void> {
  const ids = (await allMail()).filter((mail) => mail.queue_name === "deferred").map((mail) => mail.queue_id);
  void await inMailServer(["sh", "-c", 'for id in "$@"; do postqueue -i "$id"; done', "sh", ...ids]);
}

/** Lets the time in the queue end for one message, as after 5 days. */
export async function expireMail(id: string): Promise<void> {
  void await inMailServer(["postsuper", "-e", id]);
  await flushQueue();
}

/** Starts attempts until the server has received a message with this text. */
export async function expectAfterRetry(server: NextHop, text: string, count = 1): Promise<void> {
  await expect
    .poll(async () => {
      await flushQueue();
      return (await receivedMails(server, text)).length;
    }, { message: `${server} receives the waiting mail`, intervals: retryWaits(2000, 8000), timeout: 90_000 })
    .toBeGreaterThanOrEqual(count);
}
