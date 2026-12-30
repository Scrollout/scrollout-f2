import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";
import { logLines } from "./lib/logs.ts";
import { receivedMails, sendMails, type Mail } from "./lib/mail.ts";
import { testMessage } from "./lib/messages.ts";
import { accepted } from "./lib/replies.ts";
import { administratorApi } from "./lib/settings-api.ts";

/** The time that 95 % of the answers do not exceed, in milliseconds. */
function percentile95(times: readonly number[]): number {
  const sorted = times.toSorted((a, b) => a - b);
  return sorted[Math.ceil(sorted.length * 0.95) - 1] ?? Number.NaN;
}

test("100 messages in parallel are delivered, and smtp-access answers in time (FR-033, FR-040)", async () => {
  /** plan.md, "Performance Goals": 95 % of the answers within 50 ms. */
  const threshold = 50;
  /** Postfix allows 50 connections for each client. */
  const messagesOfClient = 50;
  test.setTimeout(120_000);
  const domain = `load-${randomUUID().slice(0, 8)}.example`;
  void await (await administratorApi()).apply(domain, { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 });
  const clients = ["client-1", "client-2"] as const;
  const batches = await Promise.all(
    clients.map(async (client) => {
      const mails = Array.from({ length: messagesOfClient }, async (_, index): Promise<Mail> => {
        const recipient = `${client}-${index}@${domain}`;
        return { from: "sender@outside.example", recipients: [recipient], message: (await testMessage("clean", recipient)).text };
      });
      return { client, mails: await Promise.all(mails) };
    }),
  );
  const start = new Date();
  const results = (await Promise.all(batches.map(async ({ client, mails }) => await sendMails(mails, client)))).flat();
  const end = new Date();
  expect(results.filter((result) => !accepted.test(result.data ?? ""))).toEqual([]);
  const count = clients.length * messagesOfClient;
  expect(results).toHaveLength(count);
  await expect.poll(async () => (await receivedMails("next-hop-1", domain)).length, { timeout: 60_000 }).toBe(count);

  const lines = (await logLines("smtp-access")).filter((line) => {
    const time = new Date(String(line["time"]));
    return time >= start && time <= end;
  });
  const answers = {
    Postfix: lines.filter((line) => line["domain"] === domain),
    Rspamd: lines.filter((line) => line["route"] === "POST /messageSettings"),
  };
  for (const [caller, found] of Object.entries(answers)) {
    expect(found, `answers to ${caller}`).toHaveLength(count);
    const times = found.map((line) => Number(line["durationMs"]));
    const result = percentile95(times);
    void test.info().annotations.push({ type: caller, description: `95 % within ${result} ms, slowest ${Math.max(...times)} ms` });
    expect(result, `95 % of the answers to ${caller}`).toBeLessThanOrEqual(threshold);
  }
});
