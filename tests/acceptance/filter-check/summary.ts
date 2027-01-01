/** The result of the filter check: as text for the log, and in Markdown. */

/** Normal messages of one source. `rejected` has one number for each level. */
export interface Source {
  readonly name: string;
  readonly messages: number;
  readonly rejected: readonly number[];
}

/** A message with a wrong reply, or with one that is better than its line in known-refusals.tsv. `replies` and `wanted` have one word for each level. */
export interface Difference {
  readonly name: string;
  readonly replies: readonly string[];
  readonly wanted: readonly string[];
}

export interface Hidden {
  /** The start of the names of these messages. */
  readonly prefix: string;
  /** What the messages hide. */
  readonly what: string;
  readonly messages: number;
  readonly levels: readonly number[];
}

export interface Results {
  readonly levels: readonly number[];
  readonly sources: readonly Source[];
  readonly hidden: readonly Hidden[];
  readonly newRefusals: readonly Difference[];
  readonly delivered: readonly Difference[];
  readonly noLongerRejected: readonly Difference[];
  /** Messages that must get a temporary reply. */
  readonly temporary: { readonly messages: number; readonly wrong: readonly Difference[] };
  readonly seconds: number;
}

/** A name is a text, not Markdown or HTML. */
function plain(text: string): string {
  return text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(/[\\`*_[\]|~]/gu, String.raw`\$&`).replaceAll(/\s+/gu, " ");
}

const count = (value: number): string => value.toLocaleString("en-US");
const row = (cells: readonly string[]): string => `| ${cells.join(" | ")} |`;

function table(titles: readonly string[], rows: readonly (readonly string[])[]): string[] {
  return [row(titles), row(titles.map(() => "---")), ...rows.map((cells) => row(cells)), ""];
}

function differences(title: string, levels: readonly number[], list: readonly Difference[]): string[] {
  const longestList = 100;
  if (list.length === 0) { return []; }
  const rows = list.slice(0, longestList).map(({ name, replies, wanted }) => [name, replies, wanted.join(", ")].flat().map((cell) => plain(cell)));
  return [
    `### ${title}`,
    "",
    ...table(["Message", ...levels.map((level) => `Level ${level}`), "Expected"], rows),
    ...(list.length > longestList ? [`The first ${longestList} of ${count(list.length)}. The log of the job has all of them.`, ""] : []),
  ];
}

const sum = (values: readonly number[]): number => values.reduce((total, value) => total + value, 0);

function rejectedCells(rejected: readonly number[], messages: number): string[] {
  return rejected.map((value) => `${count(value)} (${(messages === 0 ? 0 : (value / messages) * 100).toFixed(1)} %)`);
}

const lines = (list: readonly Difference[]): string => list.map(({ name, replies, wanted }) => `${name}\t${replies.join("\t")}\t(wanted: ${wanted.join(", ")})`).join("\n");

/** The text for the log. It has each message with a wrong reply. */
export function logOf({ levels, sources, hidden, newRefusals, delivered, noLongerRejected, temporary, seconds }: Results): string {
  const rejected = levels.map((level, place) => `${sum(sources.map((source) => source.rejected[place] ?? 0))} at level ${level}`);
  const texts = [
    `Normal mail: ${sum(sources.map(({ messages }) => messages))} messages. Rejected: ${rejected.join(", ")}.`,
    `Hostile mail: ${sum(hidden.map(({ messages }) => messages))} messages, each one must get a refusal.`,
    `Mail with a temporary reply: ${temporary.messages} messages.`,
    `Time: ${seconds} s.`,
  ];
  if (noLongerRejected.length > 0) {
    void texts.push(`\nNo longer rejected. Remove these lines from known-refusals.tsv:\n${lines(noLongerRejected)}`);
  }
  if (newRefusals.length > 0) {
    void texts.push(`\n${newRefusals.length} new refusals of normal mail:\n${lines(newRefusals)}`);
  }
  if (delivered.length > 0) {
    void texts.push(`\n${delivered.length} hostile messages without a refusal:\n${lines(delivered)}`);
  }
  if (temporary.wrong.length > 0) {
    void texts.push(`\n${temporary.wrong.length} messages without their temporary reply:\n${lines(temporary.wrong)}`);
  }
  if (newRefusals.length + delivered.length + temporary.wrong.length === 0) {
    void texts.push("\nNo new refusal of normal mail, each hostile message got a refusal, and each temporary reply is correct.");
  }
  return texts.join("\n");
}

/** The summary in Markdown. The workflow on GitHub shows it on the page of the run. */
export function summaryOf({ levels, sources, hidden, newRefusals, delivered, noLongerRejected, temporary, seconds }: Results): string {
  const normal = sum(sources.map(({ messages }) => messages));
  const all = normal + sum(hidden.map(({ messages }) => messages)) + temporary.messages;
  const faults = newRefusals.length + delivered.length + temporary.wrong.length;
  const rejected = levels.map((_, place) => sum(sources.map((source) => source.rejected[place] ?? 0)));
  const levelTitles = levels.map((level) => `Level ${level}`);
  return [
    faults === 0 ? `## ✅ All ${count(all)} messages got the expected reply` : `## ❌ ${count(faults)} of ${count(all)} messages got a wrong reply`,
    "",
    ...table(["Mail", "Messages", "Expected", "Result"], [
      ["**Normal mail**", count(normal), "Delivered, or a known refusal", newRefusals.length === 0 ? "✅ No new refusal" : `❌ New refusals: ${count(newRefusals.length)}`],
      ...hidden.map(({ prefix, what, messages, levels: at }) => {
        const wrong = delivered.filter(({ name }) => name.toLowerCase().startsWith(prefix)).length;
        return [`**Hostile mail** with ${what}`, count(messages), `Rejected at ${at.length === 1 ? "level" : "levels"} ${at.join(", ")}`, wrong === 0 ? "✅ All rejected" : `❌ Not rejected: ${count(wrong)}`];
      }),
      ["**Mail without settings or without a result**", count(temporary.messages), "A temporary reply", temporary.wrong.length === 0 ? "✅ All correct" : `❌ Wrong replies: ${count(temporary.wrong.length)}`],
    ]),
    ...differences("❌ Mail without its temporary reply", levels, temporary.wrong),
    ...differences("❌ Hostile mail without a refusal", levels, delivered),
    ...differences("❌ Normal mail with a new refusal", levels, newRefusals),
    ...differences("⚠️ Normal mail that is no longer rejected: remove these lines from known-refusals.tsv", levels, noLongerRejected),
    "### Normal mail that the filter rejects",
    "",
    "Level 1 is the strictest spam level. The file `known-refusals.tsv` has the reason for each of these messages.",
    "",
    ...table(levelTitles, [rejectedCells(rejected, normal)]),
    "<details><summary>Refusals for each source of normal mail</summary>",
    "",
    ...table(["Source", "Messages", ...levelTitles], sources.map((source) => [plain(source.name), count(source.messages), ...rejectedCells(source.rejected, source.messages)])),
    "</details>",
    "",
    "<details><summary>Meaning of the replies</summary>",
    "",
    ...table(["Reply", "Meaning"], [
      ["250", "The filter accepts the message"],
      ["spam", "The points of the message reach the limit of the level"],
      ["complex", "The filter cannot read all of the message"],
      ["gtube", "The message has the test text for spam filters"],
      ["-", "Not sent at this level"],
    ]),
    "</details>",
    "",
    `Time for all messages: ${seconds} s.`,
    "",
  ].join("\n");
}
