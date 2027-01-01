import { mkdirSync, writeFileSync } from "node:fs";
import { dirname } from "node:path";
import { stripVTControlCharacters } from "node:util";
import type { FullConfig, FullResult, Reporter, Suite, TestCase } from "@playwright/test/reporter";

const outcomes = ["passed", "failed", "skipped", "not run"] as const;
type Outcome = (typeof outcomes)[number];
const signs: Readonly<Record<Outcome, string>> = { passed: "✅", failed: "❌", skipped: "⚠️", "not run": "❔" };

interface Entry {
  readonly part: string;
  readonly title: string;
  readonly outcome: Outcome;
  readonly place: string;
  readonly start: number;
  readonly milliseconds: number;
  readonly errors: readonly string[];
}

function outcomeOf(test: TestCase): Outcome {
  const result = test.results.at(-1);
  if (result === undefined) { return "not run"; }
  if (result.status === "skipped") { return "skipped"; }
  return test.ok() ? "passed" : "failed";
}

/** The times and the faults of the last run of a test. */
function lastRun(test: TestCase): Pick<Entry, "start" | "milliseconds" | "errors"> {
  const result = test.results.at(-1);
  if (result === undefined) { return { start: 0, milliseconds: 0, errors: [] }; }
  return {
    start: result.startTime.getTime(),
    milliseconds: result.duration,
    errors: result.errors.map((error) => stripVTControlCharacters([error.message, error.snippet].filter(Boolean).join("\n\n"))),
  };
}

function entryOf(test: TestCase): Entry {
  // The start of the path is: root, project, file.
  const [, part = "", path = "", ...titles] = test.titlePath();
  return {
    part,
    title: titles.join(" › "),
    outcome: outcomeOf(test),
    place: `${path}:${test.location.line}`,
    ...lastRun(test),
  };
}

function duration(milliseconds: number): string {
  const seconds = milliseconds / 1000;
  return seconds < 60 ? `${seconds.toFixed(1)} s` : `${(seconds / 60).toFixed(1)} min`;
}

/** A title is a text, not Markdown or HTML. */
function plain(text: string): string {
  return text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(/[\\`*_[\]|~]/gu, String.raw`\$&`).replaceAll(/\s+/gu, " ");
}

function counts(entries: readonly Entry[]): string {
  return outcomes
    .map((outcome) => ({ outcome, count: entries.filter((entry) => entry.outcome === outcome).length }))
    .filter(({ count }) => count > 0)
    .map(({ outcome, count }) => `${signs[outcome]} ${count} ${outcome}`)
    .join(", ");
}

/** From the start of the first test to the end of the last one. Tests can run at the same time. */
function timeOf(entries: readonly Entry[]): string {
  const started = entries.filter(({ start }) => start > 0);
  if (started.length === 0) { return ""; }
  return duration(Math.max(...started.map(({ start, milliseconds }) => start + milliseconds)) - Math.min(...started.map(({ start }) => start)));
}

function failureText({ part, title, place, errors }: Entry): string[] {
  return [`### ❌ ${part}: ${plain(title)}`, "", `\`${place}\``, "", "``````text", ...errors, "``````", ""];
}

function testLine({ title, outcome, milliseconds }: Entry): string {
  const isDone = outcome === "passed" || outcome === "failed";
  return `- ${signs[outcome]} ${plain(title)} (${isDone ? duration(milliseconds) : outcome})`;
}

function heading(entries: readonly Entry[], status: FullResult["status"]): string {
  const failed = entries.filter(({ outcome }) => outcome === "failed").length;
  if (failed > 0) { return `## ❌ ${failed} of ${entries.length} tests failed`; }
  if (entries.length === 0 || status !== "passed") { return "## ❌ The run stopped before its end"; }
  if (entries.some(({ outcome }) => outcome !== "passed")) { return "## ⚠️ No test failed, but not all tests ran"; }
  return `## ✅ All ${entries.length} tests passed`;
}

function summaryOf(entries: readonly Entry[], subjects: ReadonlyMap<string, string>, status: FullResult["status"], errors: readonly string[]): string {
  const slowTests = 5;
  const parts = [...subjects.keys()].map((name) => ({ name, tests: entries.filter(({ part }) => part === name) })).filter(({ tests }) => tests.length > 0);
  const slowest = entries.toSorted((a, b) => b.milliseconds - a.milliseconds).slice(0, slowTests);
  return [
    heading(entries, status),
    "",
    "| Part | What it checks | Result | Time |",
    "|---|---|---|---|",
    ...parts.map(({ name, tests }) => `| **${name}** | ${subjects.get(name) ?? ""} | ${counts(tests)} | ${timeOf(tests)} |`),
    "",
    ...(errors.length > 0 ? ["### ❌ Errors outside a test", "", "``````text", ...errors, "``````", ""] : []),
    ...entries.filter(({ outcome }) => outcome === "failed").flatMap((entry) => failureText(entry)),
    "<details><summary>All tests</summary>",
    "",
    ...parts.map(({ name, tests }) => `**${name}**\n\n${tests.map((entry) => testLine(entry)).join("\n")}\n`),
    "</details>",
    "",
    `<details><summary>The ${slowest.length} slowest tests</summary>`,
    "",
    "| Time | Part | Test |",
    "|---|---|---|",
    ...slowest.map(({ part, title, milliseconds }) => `| ${duration(milliseconds)} | ${part} | ${plain(title)} |`),
    "",
    "</details>",
    "",
  ].join("\n");
}

/** Writes a summary in Markdown. The workflow on GitHub shows it on the page of the run. */
export default class SummaryReporter implements Reporter {
  readonly #errors: string[] = [];
  #subjects: ReadonlyMap<string, string> = new Map();
  #suite: Suite | undefined;

  onBegin(config: FullConfig, suite: Suite): void {
    this.#suite = suite;
    this.#subjects = new Map(config.projects.map(({ name, metadata }) => [name, String(metadata["subject"] ?? "")]));
  }

  onError(error: { readonly message?: string }): void {
    void this.#errors.push(stripVTControlCharacters(error.message ?? "unknown"));
  }

  onEnd(result: FullResult): void {
    /** Playwright empties this folder at the start of each run. */
    const file = "test-results/summary.md";
    void mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, summaryOf((this.#suite?.allTests() ?? []).map((test) => entryOf(test)), this.#subjects, result.status, this.#errors));
  }

  printsToStdio(): boolean {
    return false;
  }
}
