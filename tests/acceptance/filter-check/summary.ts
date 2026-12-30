/** The result of the filter check in Markdown. The workflow on GitHub shows it on the page of the run. */

const longestList = 100;

/** Normal messages of one source. `refused` has one number for each level. */
export interface Source {
  readonly name: string;
  readonly messages: number;
  readonly refused: readonly number[];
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
  readonly noLongerRefused: readonly Difference[];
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

function refusedCells(refused: readonly number[], messages: number): string[] {
  return refused.map((value) => `${count(value)} (${(messages === 0 ? 0 : (value / messages) * 100).toFixed(1)} %)`);
}

export function summaryOf({ levels, sources, hidden, newRefusals, delivered, noLongerRefused, temporary, seconds }: Results): string {
  const normal = sum(sources.map(({ messages }) => messages));
  const all = normal + sum(hidden.map(({ messages }) => messages)) + temporary.messages;
  const faults = newRefusals.length + delivered.length + temporary.wrong.length;
  const refused = levels.map((_, place) => sum(sources.map((source) => source.refused[place] ?? 0)));
  const levelTitles = levels.map((level) => `Level ${level}`);
  return [
    faults === 0 ? `## ✅ All ${count(all)} messages got the expected reply` : `## ❌ ${count(faults)} of ${count(all)} messages got a wrong reply`,
    "",
    ...table(["Mail", "Messages", "Expected", "Result"], [
      ["**Normal mail**", count(normal), "Delivered, or a known refusal", newRefusals.length === 0 ? "✅ No new refusal" : `❌ New refusals: ${count(newRefusals.length)}`],
      ...hidden.map(({ prefix, what, messages, levels: at }) => {
        const wrong = delivered.filter(({ name }) => name.toLowerCase().startsWith(prefix)).length;
        return [`**Hostile mail** with ${what}`, count(messages), `Refused at ${at.length === 1 ? "level" : "levels"} ${at.join(", ")}`, wrong === 0 ? "✅ All refused" : `❌ Not refused: ${count(wrong)}`];
      }),
      ["**Mail without settings or without a result**", count(temporary.messages), "A temporary reply", temporary.wrong.length === 0 ? "✅ All correct" : `❌ Wrong replies: ${count(temporary.wrong.length)}`],
    ]),
    ...differences("❌ Mail without its temporary reply", levels, temporary.wrong),
    ...differences("❌ Hostile mail without a refusal", levels, delivered),
    ...differences("❌ Normal mail with a new refusal", levels, newRefusals),
    ...differences("⚠️ Normal mail that is no longer refused: remove these lines from known-refusals.tsv", levels, noLongerRefused),
    "### Normal mail that the filter refuses",
    "",
    "Level 1 is the strictest spam level. The file `known-refusals.tsv` has the reason for each of these messages.",
    "",
    ...table(levelTitles, [refusedCells(refused, normal)]),
    "<details><summary>Refusals for each source of normal mail</summary>",
    "",
    ...table(["Source", "Messages", ...levelTitles], sources.map((source) => [plain(source.name), count(source.messages), ...refusedCells(source.refused, source.messages)])),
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
