/**
 * Sends normal and hostile mail through the mail path, and compares each reply with the wanted one:
 * `check.ts <folder with the collections> <each nth message of them> <regular expression for the names>`.
 * Known refusals of normal mail, with their reasons, are in known-refusals.tsv.
 */
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { connect } from "node:net";
import { setTimeout as sleep } from "node:timers/promises";
import { accepted, gtube, spam, tooComplex } from "../lib/reply-texts.ts";
import { sendMessage, Session } from "../lib/smtp-client.ts";
import { collections } from "./collections.ts";
import { hostileMail } from "./hostile.ts";
import { normalMail } from "./normal.ts";

export type Level = 1 | 5 | 10;

export interface Message {
  readonly name: string;
  /** Complete message, lines with CRLF, one character for each byte. */
  readonly text: string;
  readonly levels: readonly Level[];
}

const levels: readonly Level[] = [1, 5, 10];
const recipientOf = (level: Level): string => `user@level-${level}.example`;

/** Plays `config-read` for smtp-access: one published revision with a domain for each level. No next hop takes the mail. */
function publishSettings(): void {
  const domains = levels.map((level) => ({ domain: `level-${level}.example`, nextHop: { host: "mta-in", port: 9 }, spamLevel: level }));
  const answers: Readonly<Record<string, unknown>> = {
    "/publishedRevisions": { current: 1, newestApplied: 1, revisions: [1], refused: [] },
    "/publishedRevisions/1": { formatVersion: 1, revision: 1, domains },
  };
  createServer((request, response) => {
    const answer = answers[request.url ?? ""];
    response.writeHead(answer === undefined ? 404 : 200, { "Content-Type": "application/json" });
    response.end(JSON.stringify(answer ?? {}));
  }).listen(8081);
}

/** The replies to one message, one level after the other in the same session. */
async function repliesTo(message: Message): Promise<Map<Level, string>> {
  const replies = new Map<Level, string>();
  const session = new Session(connect(25, "mta-in"), 60_000);
  try {
    // Postfix gets the address of the client from the proxy in front of it.
    await session.command("PROXY TCP4 203.0.113.9 192.0.2.25 40000 25");
    await session.command("EHLO client.outside.example");
    for (const level of message.levels) {
      // oxlint-disable no-await-in-loop -- SMTP sends one command after the other.
      await session.command("MAIL FROM:<sender@outside.example>");
      const recipient = await session.command(`RCPT TO:<${recipientOf(level)}>`);
      replies.set(level, recipient.startsWith("2") ? await sendMessage(session, message.text) : recipient);
      // oxlint-enable no-await-in-loop
    }
  } catch (error) {
    for (const level of message.levels) {
      if (!replies.has(level)) {
        replies.set(level, session.shutDown ?? String(error));
      }
    }
  } finally {
    session.close();
  }
  return replies;
}

/** The words of the list for the replies of contracts/smtp-replies.md. */
function wordFor(reply: string): string {
  if (accepted.test(reply)) {
    return "250";
  }
  return { [spam]: "spam", [tooComplex]: "complex", [gtube]: "gtube" }[reply] ?? reply;
}

async function waitForMailPath(): Promise<void> {
  const probe: Message = { name: "probe", text: "Subject: probe\r\n\r\nHello\r\n", levels: [10] };
  for (let attempt = 0; attempt < 60; attempt += 1) {
    // oxlint-disable no-await-in-loop -- one try after the other.
    const reply = (await repliesTo(probe)).get(10) ?? "";
    if (accepted.test(reply)) {
      return;
    }
    await sleep(500);
    // oxlint-enable no-await-in-loop
  }
  throw new Error("the mail path did not start");
}

/** All replies as words. Some messages are on their way at the same time. */
async function sendAll(messages: readonly Message[], sessions: number): Promise<Map<string, string>[]> {
  const results: Map<string, string>[] = [];
  let next = 0;
  await Promise.all(Array.from({ length: sessions }, async () => {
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

/** Name of a message → its wanted words at levels 1, 5 and 10. */
function knownRefusals(): ReadonlyMap<string, readonly string[]> {
  const lines = readFileSync(new URL("known-refusals.tsv", import.meta.url), "utf8").split("\n");
  return new Map(lines.filter((line) => line !== "" && !line.startsWith("#")).map((line) => {
    const [name = "", ...rest] = line.split("\t");
    if (rest.length !== 4 || rest[3] === "") {
      throw new Error(`known-refusals.tsv: wrong line for ${name}`);
    }
    return [name, rest.slice(0, 3)];
  }));
}

interface Report {
  readonly faults: string[];
  readonly notes: string[];
}

function checkNormal(messages: readonly Message[], results: readonly ReadonlyMap<string, string>[], report: Report): void {
  const known = knownRefusals();
  const refused = new Map<Level, number>(levels.map((level) => [level, 0]));
  for (const [index, message] of messages.entries()) {
    const wanted = known.get(message.name) ?? ["250", "250", "250"];
    const words = levels.map((level) => results[index]?.get(String(level)) ?? "-");
    for (const [place, level] of levels.entries()) {
      if (words[place] !== "250" && words[place] !== "-") {
        refused.set(level, (refused.get(level) ?? 0) + 1);
      }
    }
    if (words.some((word, place) => word !== "-" && word !== "250" && word !== wanted[place])) {
      report.faults.push(`normal mail\t${message.name}\t${words.join("\t")}\t(wanted: ${wanted.join(", ")})`);
    } else if (words.some((word, place) => word !== "-" && word !== wanted[place])) {
      report.notes.push(`${message.name}\t${words.join("\t")}\t(known-refusals.tsv: ${wanted.join(", ")})`);
    }
  }
  console.log(`Normal mail: ${messages.length} messages. Refused: ${levels.map((level) => `${refused.get(level)} at level ${level}`).join(", ")}.`);
}

function checkHostile(messages: readonly Message[], results: readonly ReadonlyMap<string, string>[], report: Report): void {
  for (const [index, { name }] of messages.entries()) {
    const wrong = [...(results[index] ?? [])].filter(([, word]) => !["spam", "complex", "gtube"].includes(word));
    if (wrong.length > 0) {
      report.faults.push(`hostile mail\t${name}\t${wrong.map(([level, word]) => `level ${level}: ${word}`).join(", ")}`);
    }
  }
  console.log(`Hostile mail: ${messages.length} messages, each one must get a refusal.`);
}

const isLarge = (message: Message): boolean => message.text.length > 5_000_000;

async function main(folder: string, step: number, wanted: RegExp): Promise<void> {
  publishSettings();
  await waitForMailPath();
  const start = Date.now();
  // The recipient in the header is only a text. The envelope decides the level.
  const recipient = "user@level-1.example";
  const normal = [...normalMail(recipient), ...collections(folder).filter((_, index) => index % step === 0)].filter(({ name }) => wanted.test(name));
  const hostile = hostileMail(recipient).filter(({ name }) => wanted.test(name));
  const all = [...hostile, ...normal];
  if (all.length === 0) {
    throw new Error(`No message has a name like: ${wanted.source}`);
  }
  // Large messages one after the other, so each one has the complete memory of the filter.
  const large = all.filter((message) => isLarge(message));
  const small = all.filter((message) => !isLarge(message));
  const largeResults = await sendAll(large, 1);
  const smallResults = await sendAll(small, 30);
  const resultOf = new Map([...large.map((message, index) => [message, largeResults[index]] as const), ...small.map((message, index) => [message, smallResults[index]] as const)]);
  const resultsOf = (messages: readonly Message[]): ReadonlyMap<string, string>[] => messages.map((message) => resultOf.get(message) ?? new Map<string, string>());
  const report: Report = { faults: [], notes: [] };
  checkNormal(normal, resultsOf(normal), report);
  checkHostile(hostile, resultsOf(hostile), report);
  console.log(`Time: ${Math.round((Date.now() - start) / 1000)} s.`);
  if (report.notes.length > 0) {
    console.log(`\nNo longer refused. Remove these lines from known-refusals.tsv:\n${report.notes.join("\n")}`);
  }
  if (report.faults.length > 0) {
    console.log(`\n${report.faults.length} faults:\n${report.faults.join("\n")}`);
  } else {
    console.log("\nNo new refusal of normal mail, and each hostile message got a refusal.");
  }
  process.exit(report.faults.length > 0 ? 1 : 0);
}

await main(process.argv[2] ?? "", Number(process.argv[3] ?? "1"), new RegExp(process.argv[4] ?? "", "u"));
