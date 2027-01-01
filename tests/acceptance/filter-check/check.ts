/**
 * Sends normal and hostile mail through the mail path, and compares each reply with the wanted one:
 * `check.ts <folder with the collections> <each nth message of them> <regular expression for the names>`.
 * Known refusals of normal mail, with their reasons, are in known-refusals.tsv.
 */
import { writeFileSync } from "node:fs";
import { accepted, gtube, spam, tooComplex } from "../lib/reply-texts.ts";
import { collections } from "./collections.ts";
import { checkHostile, checkNormal, checkTemporary, knownRefusals, levels } from "./compare.ts";
import { hostileMail } from "./hostile.ts";
import { normalMail } from "./normal.ts";
import { repliesTo, waitForMailPath, type Message } from "./mail-path.ts";
import { MessageSettings, publishSettings } from "./other-services.ts";
import { logOf, summaryOf, type Results } from "./summary.ts";
import { withoutResult, withoutSettings } from "./temporary.ts";

/** The words of the list for the replies of contracts/smtp-replies.md. */
function wordFor(reply: string): string {
  if (accepted.test(reply)) {
    return "250";
  }
  return { [spam]: "spam", [tooComplex]: "complex", [gtube]: "gtube" }[reply] ?? reply;
}

/** All replies as words. Some messages are on their way at the same time. */
async function sendAll(messages: readonly Message[], sessions: number): Promise<Map<string, string>[]> {
  const results: Map<string, string>[] = [];
  let next = 0;
  void await Promise.all(Array.from({ length: sessions }, async () => {
    for (let index = next++; index < messages.length; index = next++) {
      const message = messages[index];
      if (message !== undefined) {
        // oxlint-disable-next-line no-await-in-loop -- each session sends one message after the other.
        const replies = await repliesTo(message);
        results[index] = new Map([...replies].map(([level, reply]) => [String(level), wordFor(reply)]));
      }
    }
  }));
  return results;
}

const isLarge = (message: Message): boolean => message.text.length > 5_000_000;

async function main(folder: string, step: number, wanted: RegExp): Promise<void> {
  // No next hop takes the mail.
  publishSettings(levels.map((level) => ({ domain: `level-${level}.example`, nextHop: { host: "mta-in", port: 9 }, spamLevel: level })));
  const settings = new MessageSettings();
  settings.listen();
  await waitForMailPath();
  const start = Date.now();
  // The recipient in the header is only a text. The envelope decides the level.
  const recipient = "user@level-1.example";
  const normal = [...normalMail(recipient), ...collections(folder).filter((_, index) => index % step === 0)].filter(({ name }) => wanted.test(name));
  const hostile = hostileMail(recipient).filter(({ name }) => wanted.test(name));
  const noResult = withoutResult(recipient).filter(({ name }) => wanted.test(name));
  const noSettings = withoutSettings(recipient).filter(({ name }) => wanted.test(name));
  const all = [...noResult, ...hostile, ...normal];
  if (all.length + noSettings.length === 0) {
    throw new Error(`No message has a name like: ${wanted.source}`);
  }
  // Large messages one after the other, so each one has the complete memory of the filter.
  const large = all.filter((message) => isLarge(message));
  const small = all.filter((message) => !isLarge(message));
  const largeResults = await sendAll(large, 1);
  const smallResults = await sendAll(small, 30);
  const resultOf = new Map([...large.map((message, index) => [message, largeResults[index]] as const), ...small.map((message, index) => [message, smallResults[index]] as const)]);
  const resultsOf = (messages: readonly Message[]): ReadonlyMap<string, string>[] => messages.map((message) => resultOf.get(message) ?? new Map<string, string>());
  settings.goAway();
  const temporaryResults = [...resultsOf(noResult), ...await sendAll(noSettings, 30)];
  const report: Results = {
    levels, temporary: checkTemporary([...noResult, ...noSettings], temporaryResults), ...checkNormal(normal, resultsOf(normal), knownRefusals()), ...checkHostile(hostile, resultsOf(hostile)), seconds: Math.round((Date.now() - start) / 1000),
  };
  console.log(logOf(report));
  writeFileSync("/output/summary.md", summaryOf(report));
  const faults = settings.faults();
  if (faults.length > 0) {
    console.log(`\nRspamd breaks the contract of the message settings:\n${faults.join("\n")}`);
  }
  process.exit(report.newRefusals.length + report.delivered.length + report.temporary.wrong.length + faults.length > 0 ? 1 : 0);
}

await main(process.argv[2] ?? "", Number(process.argv[3] ?? "1"), new RegExp(process.argv[4] ?? "", "u"));
