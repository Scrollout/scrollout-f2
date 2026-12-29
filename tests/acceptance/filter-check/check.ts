/**
 * Sends normal and hostile mail through the mail path, and compares each reply with the wanted one:
 * `check.ts <folder with the collections> <each nth message of them> <regular expression for the names>`.
 * Known refusals of normal mail, with their reasons, are in known-refusals.tsv.
 */
import { readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { connect } from "node:net";
import { setTimeout as sleep } from "node:timers/promises";
import { accepted, gtube, spam, tooComplex } from "../lib/reply-texts.ts";
import { sendMessage, Session } from "../lib/smtp-client.ts";
import { collections } from "./collections.ts";
import { hostileMail } from "./hostile.ts";
import { normalMail } from "./normal.ts";
import { summaryOf, type Difference, type Results } from "./summary.ts";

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

/** The name of a source, e.g. "easy_ham". The files of a mailing list have one file for each month. */
const sourceOf = (name: string): string => (name.split("/")[0] ?? "").replace(/_\d{4}-\d{2}\.mail$/u, "");

function checkNormal(messages: readonly Message[], results: readonly ReadonlyMap<string, string>[]): Pick<Results, "sources" | "newRefusals" | "noLongerRefused"> {
  const known = knownRefusals();
  const sources = new Map<string, { name: string; messages: number; refused: number[] }>();
  const newRefusals: Difference[] = [];
  const noLongerRefused: Difference[] = [];
  for (const [index, { name }] of messages.entries()) {
    const wanted = known.get(name) ?? levels.map(() => "250");
    const replies = levels.map((level) => results[index]?.get(String(level)) ?? "-");
    const source = sources.get(sourceOf(name)) ?? { name: sourceOf(name), messages: 0, refused: levels.map(() => 0) };
    source.messages += 1;
    source.refused = source.refused.map((number, place) => number + (replies[place] === "250" || replies[place] === "-" ? 0 : 1));
    sources.set(sourceOf(name), source);
    if (replies.some((word, place) => word !== "-" && word !== "250" && word !== wanted[place])) {
      newRefusals.push({ name, replies, wanted });
    } else if (replies.some((word, place) => word !== "-" && word !== wanted[place])) {
      noLongerRefused.push({ name, replies, wanted });
    }
  }
  return { sources: [...sources.values()], newRefusals, noLongerRefused };
}

function checkHostile(messages: readonly Message[], results: readonly ReadonlyMap<string, string>[]): Pick<Results, "hidden" | "delivered"> {
  const delivered: Difference[] = [];
  for (const [index, { name }] of messages.entries()) {
    const replies = levels.map((level) => results[index]?.get(String(level)) ?? "-");
    if (replies.some((word) => !["-", "spam", "complex", "gtube"].includes(word))) {
      delivered.push({ name, replies, wanted: ["a refusal"] });
    }
  }
  const hidden = [["hostile/gtube", "the hidden test text GTUBE"], ["hostile/link", "a hidden phishing link"]].map(([prefix = "", what = ""]) => {
    const found = messages.filter(({ name }) => name.toLowerCase().startsWith(prefix));
    return { prefix, what, messages: found.length, levels: found[0]?.levels ?? [] };
  });
  return { hidden: hidden.filter(({ messages: number }) => number > 0), delivered };
}

const lines = (list: readonly Difference[]): string => list.map(({ name, replies, wanted }) => `${name}\t${replies.join("\t")}\t(wanted: ${wanted.join(", ")})`).join("\n");
const total = (numbers: readonly number[]): number => numbers.reduce((sum, number) => sum + number, 0);

function print({ sources, hidden, newRefusals, delivered, noLongerRefused, seconds }: Results): void {
  const refused = levels.map((level, place) => `${total(sources.map((source) => source.refused[place] ?? 0))} at level ${level}`);
  console.log(`Normal mail: ${total(sources.map(({ messages }) => messages))} messages. Refused: ${refused.join(", ")}.`);
  console.log(`Hostile mail: ${total(hidden.map(({ messages }) => messages))} messages, each one must get a refusal.`);
  console.log(`Time: ${seconds} s.`);
  if (noLongerRefused.length > 0) {
    console.log(`\nNo longer refused. Remove these lines from known-refusals.tsv:\n${lines(noLongerRefused)}`);
  }
  if (newRefusals.length > 0) {
    console.log(`\n${newRefusals.length} new refusals of normal mail:\n${lines(newRefusals)}`);
  }
  if (delivered.length > 0) {
    console.log(`\n${delivered.length} hostile messages without a refusal:\n${lines(delivered)}`);
  }
  if (newRefusals.length + delivered.length === 0) {
    console.log("\nNo new refusal of normal mail, and each hostile message got a refusal.");
  }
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
  const report: Results = {
    levels, ...checkNormal(normal, resultsOf(normal)), ...checkHostile(hostile, resultsOf(hostile)), seconds: Math.round((Date.now() - start) / 1000),
  };
  print(report);
  writeFileSync("/output/summary.md", summaryOf(report));
  process.exit(report.newRefusals.length + report.delivered.length > 0 ? 1 : 0);
}

await main(process.argv[2] ?? "", Number(process.argv[3] ?? "1"), new RegExp(process.argv[4] ?? "", "u"));
