import assert from "node:assert/strict";
import { test } from "node:test";
import { checkHostile, checkNormal, checkTemporary, knownRefusals, levels } from "../filter-check/compare.ts";
import type { Level } from "../filter-check/mail-path.ts";
import { logOf, type Results } from "../filter-check/summary.ts";

/** Messages with these names. Only the names and the levels count here. */
function messagesWith(names: readonly string[], at: readonly Level[] = levels): { name: string; text: string; levels: readonly Level[] }[] {
  return names.map((name) => ({ name, text: "", levels: at }));
}

/** The words for levels 1, 5 and 10. A message that was not sent at a level has no word for it. */
function words(...list: readonly string[]): ReadonlyMap<string, string> {
  return new Map(list.map((word, place) => [String(levels[place]), word]));
}

void test("a refusal of normal mail is new, if the list of known refusals has another word", () => {
  const names = ["easy_ham/1", "easy_ham/2", "easy_ham/3", "list_2003-01.mail/1", "list_2003-02.mail/1"];
  const known = new Map([["easy_ham/2", ["spam", "250", "250"]], ["easy_ham/3", ["spam", "spam", "250"]], ["list_2003-01.mail/1", ["spam", "250", "250"]]]);
  const results = [words("250", "250", "250"), words("spam", "250", "250"), words("spam", "250", "250"), words("complex", "250", "250"), words("250", "spam")];
  assert.deepEqual(checkNormal(messagesWith(names), results, known), {
    sources: [{ name: "easy_ham", messages: 3, rejected: [2, 0, 0] }, { name: "list", messages: 2, rejected: [1, 1, 0] }],
    newRefusals: [
      { name: "list_2003-01.mail/1", replies: ["complex", "250", "250"], wanted: ["spam", "250", "250"] },
      { name: "list_2003-02.mail/1", replies: ["250", "spam", "-"], wanted: ["250", "250", "250"] },
    ],
    noLongerRejected: [{ name: "easy_ham/3", replies: ["spam", "250", "250"], wanted: ["spam", "spam", "250"] }],
  });
});

void test("a message without a result counts for its source, and is no difference", () => {
  const sources = [{ name: "made", messages: 1, rejected: [0, 0, 0] }];
  assert.deepEqual(checkNormal(messagesWith(["made/1"]), [], new Map()), { sources, newRefusals: [], noLongerRejected: [] });
});

void test("each known refusal has a word for each level", () => {
  const known = knownRefusals();
  assert.ok(known.size > 0);
  const wrong = [...known].filter(([, wanted]) => wanted.length !== levels.length || wanted.some((word) => !["250", "spam", "complex"].includes(word)));
  assert.deepEqual(wrong, []);
});

void test("a hostile message needs a refusal at each of its levels", () => {
  const messages = [...messagesWith(["hostile/GTUBE in a text", "hostile/gtube in a file"]), ...messagesWith(["hostile/link in a text"], [1])];
  assert.deepEqual(checkHostile(messages, [words("gtube", "complex", "gtube"), words("gtube", "250", "gtube"), words("spam")]), {
    hidden: [
      { prefix: "hostile/gtube", what: "the hidden test text GTUBE", messages: 2, levels },
      { prefix: "hostile/link", what: "a hidden phishing link", messages: 1, levels: [1] },
    ],
    delivered: [{ name: "hostile/gtube in a file", replies: ["gtube", "250", "gtube"], wanted: ["a refusal"] }],
  });
});

void test("mail without settings needs its own temporary reply", () => {
  const messages = ["a", "b"].map((name) => ({ name, text: "", levels: [10] as const, reply: "451 later" }));
  const results = [new Map([["10", "451 later"]]), new Map([["10", "250"]])];
  assert.deepEqual(checkTemporary(messages, results), { messages: 2, wrong: [{ name: "b", replies: ["-", "-", "250"], wanted: ["451 later"] }] });
});

const correct: Results = {
  levels,
  sources: [{ name: "easy_ham", messages: 3, rejected: [2, 1, 0] }, { name: "list", messages: 2, rejected: [1, 0, 0] }],
  hidden: [{ prefix: "hostile/link", what: "a hidden phishing link", messages: 4, levels: [1] }],
  newRefusals: [],
  delivered: [],
  noLongerRejected: [],
  temporary: { messages: 6, wrong: [] },
  seconds: 7,
};
const numbers = `Normal mail: 5 messages. Rejected: 3 at level 1, 1 at level 5, 0 at level 10.
Hostile mail: 4 messages, each one must get a refusal.
Mail with a temporary reply: 6 messages.
Time: 7 s.`;

void test("the log of a correct run has the numbers, and says that no reply is wrong", () => {
  assert.equal(logOf(correct), `${numbers}

No new refusal of normal mail, each hostile message got a refusal, and each temporary reply is correct.`);
});

function difference(name: string, wanted: string): Results["delivered"][number] {
  return { name, replies: ["250", "spam", "-"], wanted: [wanted, "250"] };
}

void test("the log has each message with a wrong reply", () => {
  const wrong: Results = {
    ...correct,
    noLongerRejected: [difference("one", "complex")],
    newRefusals: [difference("two", "250"), difference("three", "250")],
    delivered: [difference("four", "a refusal")],
    temporary: { messages: 6, wrong: [difference("five", "451 later")] },
  };
  assert.equal(logOf(wrong), `${numbers}

No longer rejected. Remove these lines from known-refusals.tsv:
one\t250\tspam\t-\t(wanted: complex, 250)

2 new refusals of normal mail:
two\t250\tspam\t-\t(wanted: 250, 250)
three\t250\tspam\t-\t(wanted: 250, 250)

1 hostile messages without a refusal:
four\t250\tspam\t-\t(wanted: a refusal, 250)

1 messages without their temporary reply:
five\t250\tspam\t-\t(wanted: 451 later, 250)`);
});
