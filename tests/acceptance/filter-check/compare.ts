/** Compares the replies to all messages with the wanted ones. */
import { readFileSync } from "node:fs";
import type { Level, Message } from "./mail-path.ts";
import type { Difference, Results } from "./summary.ts";
import type { WithReply } from "./temporary.ts";

/** Each list of words has one word for each of these levels. */
export const levels: readonly Level[] = [1, 5, 10];

/** Name of a message → its wanted words at levels 1, 5 and 10. */
export function knownRefusals(): ReadonlyMap<string, readonly string[]> {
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

/** `results` has the words for each message. `known` has the wanted words for some of them. Each other message must get "250". */
export function checkNormal(
  messages: readonly Message[],
  results: readonly ReadonlyMap<string, string>[],
  known: ReadonlyMap<string, readonly string[]>,
): Pick<Results, "sources" | "newRefusals" | "noLongerRejected"> {
  const sources = new Map<string, { name: string; messages: number; rejected: number[] }>();
  const newRefusals: Difference[] = [];
  const noLongerRejected: Difference[] = [];
  for (const [index, { name }] of messages.entries()) {
    const wanted = known.get(name) ?? levels.map(() => "250");
    const replies = levels.map((level) => results[index]?.get(String(level)) ?? "-");
    const source = sources.get(sourceOf(name)) ?? { name: sourceOf(name), messages: 0, rejected: levels.map(() => 0) };
    source.messages += 1;
    source.rejected = source.rejected.map((number, place) => number + (replies[place] === "250" || replies[place] === "-" ? 0 : 1));
    void sources.set(sourceOf(name), source);
    if (replies.some((word, place) => word !== "-" && word !== "250" && word !== wanted[place])) {
      void newRefusals.push({ name, replies, wanted });
    } else if (replies.some((word, place) => word !== "-" && word !== wanted[place])) {
      void noLongerRejected.push({ name, replies, wanted });
    }
  }
  return { sources: [...sources.values()], newRefusals, noLongerRejected };
}

/** Each hostile message must get a refusal at each of its levels. */
export function checkHostile(messages: readonly Message[], results: readonly ReadonlyMap<string, string>[]): Pick<Results, "hidden" | "delivered"> {
  const delivered: Difference[] = [];
  for (const [index, { name }] of messages.entries()) {
    const replies = levels.map((level) => results[index]?.get(String(level)) ?? "-");
    if (replies.some((word) => !["-", "spam", "complex", "gtube"].includes(word))) {
      void delivered.push({ name, replies, wanted: ["a refusal"] });
    }
  }
  const hidden = [["hostile/gtube", "the hidden test text GTUBE"], ["hostile/link", "a hidden phishing link"]].map(([prefix = "", what = ""]) => {
    const found = messages.filter(({ name }) => name.toLowerCase().startsWith(prefix));
    return { prefix, what, messages: found.length, levels: found[0]?.levels ?? [] };
  });
  return { hidden: hidden.filter(({ messages: number }) => number > 0), delivered };
}

/** Each of these messages must get its own temporary reply. */
export function checkTemporary(messages: readonly WithReply[], results: readonly ReadonlyMap<string, string>[]): Results["temporary"] {
  const answered = messages.map(({ name, reply }, index) => ({ name, replies: levels.map((level) => results[index]?.get(String(level)) ?? "-"), wanted: [reply] }));
  return { messages: messages.length, wrong: answered.filter(({ replies, wanted }) => replies.some((reply) => reply !== "-" && reply !== wanted[0])) };
}

