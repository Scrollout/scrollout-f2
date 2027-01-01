import assert from "node:assert/strict";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import type { FullConfig, FullResult, Suite, TestCase, TestResult } from "@playwright/test/reporter";
import SummaryReporter from "../lib/summary-reporter.ts";

interface Case {
  readonly part: string;
  readonly title: string;
  /** Without a result, the test did not run. */
  readonly result?: Partial<TestResult>;
}

/** The parts of a test of Playwright that the reporter reads. */
function testCase({ part, title, result }: Case): TestCase {
  const known: Partial<TestCase> = {
    titlePath: () => ["", part, `${part}.spec.ts`, title],
    location: { file: `/tests/${part}.spec.ts`, line: 12, column: 1 },
    ok: () => result?.status === "passed",
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- the reporter reads no other value.
    results: result === undefined ? [] : [{ errors: [], startTime: new Date(1000), duration: 2000, ...result } as TestResult],
  };
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- as above.
  return known as TestCase;
}

/** The text of the summary after a run with these tests. */
async function summaryOf(status: FullResult["status"], cases: readonly Case[], error?: string): Promise<string> {
  const reporter = new SummaryReporter();
  const projects = [{ name: "login", metadata: { subject: "The login" } }, { name: "queue", metadata: {} }];
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- as above.
  reporter.onBegin({ projects } as unknown as FullConfig, { allTests: () => cases.map((one) => testCase(one)) } as Suite);
  if (error !== undefined) {
    reporter.onError({ message: error });
  }
  const [folder, before] = [await mkdtemp(join(tmpdir(), "f2-summary-")), process.cwd()];
  process.chdir(folder);
  try {
    reporter.onEnd({ status, startTime: new Date(0), duration: 1 });
    return await readFile("test-results/summary.md", "utf8");
  } finally {
    process.chdir(before);
    await rm(folder, { recursive: true });
  }
}

/** Fails if one of the lines is not in the text. */
function assertLines(text: string, lines: readonly string[]): void {
  const all = text.split("\n");
  assert.deepEqual(lines.filter((line) => !all.includes(line)), [], text);
}

void test("the summary has the result and the time of each part, without the values of the terminal", async () => {
  const text = await summaryOf("failed", [
    { part: "login", title: "the *first* login", result: { status: "passed" } },
    { part: "login", title: "the second login", result: { status: "failed", startTime: new Date(4000), duration: 60_000, errors: [{ message: "\u001B[31mwrong\u001B[39m", snippet: "> 12 |" }, { message: "late" }] } },
    { part: "queue", title: "a restart", result: { status: "skipped", duration: 0 } },
    { part: "queue", title: "a crash" },
  ]);
  assertLines(text, [
    "## ❌ 1 of 4 tests failed",
    "| **login** | The login | ✅ 1 passed, ❌ 1 failed | 1.1 min |",
    "| **queue** |  | ⚠️ 1 skipped, ❔ 1 not run | 0.0 s |",
    String.raw`- ✅ the \*first\* login (2.0 s)`,
    "- ❌ the second login (1.0 min)",
    "- ⚠️ a restart (skipped)",
    "- ❔ a crash (not run)",
  ]);
  assert.ok(text.includes("### ❌ login: the second login\n\n`login.spec.ts:12`\n\n``````text\nwrong\n\n> 12 |\nlate\n``````\n"), text);
});

const passed: Case = { part: "login", title: "the login", result: { status: "passed" } };
const headings: Readonly<Record<string, readonly [FullResult["status"], readonly Case[]]>> = {
  "## ✅ All 1 tests passed": ["passed", [passed]],
  "## ⚠️ No test failed, but not all tests ran": ["passed", [passed, { part: "queue", title: "a crash" }]],
  "## ❌ The run stopped before its end": ["interrupted", [passed]],
};
for (const [heading, [status, cases]] of Object.entries(headings)) {
  void test(`the summary of a run starts with "${heading}"`, async () => {
    assert.equal((await summaryOf(status, cases)).split("\n")[0], heading);
  });
}

void test("an error outside a test is in the summary", async () => {
  const text = await summaryOf("failed", [], "\u001B[31mno browser\u001B[39m");
  assert.ok(text.startsWith("## ❌ The run stopped before its end\n"), text);
  assert.ok(text.includes("### ❌ Errors outside a test\n\n``````text\nno browser\n``````\n"), text);
});
