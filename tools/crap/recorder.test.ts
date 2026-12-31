// oxlint-disable max-lines -- the tests in Node.js and in Chromium use the same programs.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";

// Each program runs in a process of its own, because the recorder reads its folder at the start and ends the program after a fault.
// The programs are texts, as changed code: they find the recorder in "globalThis".

const recorder = import.meta.resolve("./recorder.js");
const chromium = import.meta.resolve("./chromium.js");
/** The packages of this folder have Playwright. chromium.js looks for it in the current folder of the program. */
const packages = join(import.meta.dirname, "../../tests/acceptance");

const folders = mkdtempSync(join(tmpdir(), "f2-crap-"));
after(() => {
  rmSync(folders, { recursive: true });
});

function newFolder(): string {
  return mkdtempSync(join(folders, "rows-"));
}

/** Runs a program. Without a folder for the rows, the variable does not exist. */
function run(program: string, modules: readonly string[], folder?: string) {
  // An outer measurement has its own recorder in NODE_OPTIONS.
  const env = { ...process.env, CRAP_PATHS: folder, NODE_OPTIONS: undefined };
  const options = modules.flatMap((module) => ["--import", module]);
  return spawnSync(process.execPath, [...options, "--input-type=module"], { cwd: packages, env, encoding: "utf8", input: program });
}

/** The rows in each file of the folder. Each row has a line end. */
function filesIn(folder: string): string[][] {
  return readdirSync(folder).map((name) => {
    assert.match(name, /\.tsv$/u);
    const lines = readFileSync(join(folder, name), "utf8").split("\n");
    assert.equal(lines.pop(), "");
    return lines;
  });
}

/** Runs a program with the exit code 0, and gives its rows. They are all in one file. */
function rowsOf(program: string, modules: readonly string[] = [recorder]): string[] {
  const folder = newFolder();
  const { status, stdout, stderr } = run(program, modules, folder);
  assert.deepEqual({ status, stdout, stderr }, { status: 0, stdout: "", stderr: "" });
  const files = filesIn(folder);
  assert.equal(files.length, 1);
  return files.flat();
}

function row(...numbers: readonly number[]): string {
  return numbers.join("\t");
}

/** Uses each call of the recorder, in Node.js and in a page. */
const eachCall = `
  const { crapRecorder } = globalThis;
  function want(name, got, expected) {
    if (!Object.is(got, expected)) throw new Error(name + ": got " + String(got) + ", want " + String(expected));
  }
  const value = {};
  want("early", crapRecorder.early(1, 1, value), value);
  want("early again", crapRecorder.early(1, 1, 0), 0);
  want("early without a value", crapRecorder.early(1, 6), undefined);
  want("early of another module", crapRecorder.early(2, 1, "text"), "text");
  const frame = crapRecorder.enter(1, 7);
  for (const each of [true, 1, "text", value]) want("true", frame.decide(2, each), each);
  for (const each of [false, 0, "", null, undefined, Number.NaN]) want("false", frame.decide(2, each), each);
  want("hit", frame.hit(4), undefined);
  // Each "reset" takes back all counts after the mark, also a second one.
  const mark = frame.mark();
  frame.hit(4);
  frame.reset(mark);
  frame.hit(5);
  frame.reset(mark);
  frame.hit(6);
  const fault = new Error("fault");
  want("done", frame.done(fault), fault);
  // The path is complete, so these calls add nothing.
  frame.hit(5);
  want("second done", frame.done(value), value);
  // The first frame took the early counts of module 1.
  want("done without a value", crapRecorder.enter(1, 7).done(), undefined);
  crapRecorder.enter(2, 2).done();
`;
const rowsOfEachCall = [row(1, 1, 2, 4, 6, 1, 0, 2), row(1, 1, 0, 0, 0, 0, 0, 0), row(2, 1, 1)];

void test("each call of the recorder counts, and gives back its value", () => {
  assert.deepEqual(rowsOf(eachCall), rowsOfEachCall);
});

void test("nested and asynchronous calls of one module do not share their counts", () => {
  const rows = rowsOf(`
    async function call(isEarly, gate, inner) {
      const frame = crapRecorder.enter(1, 5);
      frame.decide(1, isEarly);
      inner?.();
      await gate;
      frame.decide(3, isEarly);
      return frame.done();
    }
    const gate = Promise.withResolvers();
    const nested = () => crapRecorder.enter(1, 5).done();
    const calls = [call(true, gate.promise, nested), call(false, gate.promise)];
    gate.resolve();
    await Promise.all(calls);
  `);
  assert.deepEqual(rows, [row(1, 1, 0, 0, 0, 0), row(1, 1, 1, 0, 1, 0), row(1, 1, 0, 1, 0, 1)]);
});

void test("a call without an exit gives no row", () => {
  assert.deepEqual(rowsOf("crapRecorder.enter(1, 2).hit(1); crapRecorder.enter(1, 2).done();"), [row(1, 1, 0)]);
});

void test("a row is in the file before the call returns", () => {
  const folder = newFolder();
  assert.equal(run("crapRecorder.enter(1, 1).done(); process.exit(3);", [recorder], folder).status, 3);
  assert.deepEqual(filesIn(folder), [[row(1, 1)]]);
});

/** One call for each list of counts. The first count belongs to column 1. */
function calls(columns: number, counts: readonly (readonly number[])[]): string {
  return `
    for (const counts of ${JSON.stringify(counts)}) {
      const frame = crapRecorder.enter(1, ${columns});
      frame.reset([1, ...counts]);
      frame.done();
    }`;
}

void test("only a row that adds to the rank is in the file", () => {
  // Fourth: second + third - first. Sixth: 2 * fifth - first. Seventh: the fifth one again.
  const counts = [[0, 0, 0], [1, 0, 0], [0, 1, 0], [1, 1, 0], [3, 5, 7], [6, 10, 14], [3, 5, 7]];
  const wanted = [row(1, 1, 0, 0, 0), row(1, 1, 1, 0, 0), row(1, 1, 0, 1, 0), row(1, 1, 3, 5, 7)];
  assert.deepEqual(rowsOf(calls(4, counts)), wanted);
  // The first row can also be the one with the most counts.
  const reversed = [row(1, 1, 3, 5, 7), row(1, 1, 6, 10, 14), row(1, 1, 1, 1, 0), row(1, 1, 0, 1, 0)];
  assert.deepEqual(rowsOf(calls(4, counts.toReversed())), reversed);
});

void test("only the rank is modulo the prime, not the counts in the file", () => {
  const prime = 67_108_859;
  assert.deepEqual(rowsOf(calls(2, [[prime], [0], [2 * prime], [prime + 1], [5]])), [row(1, 1, prime), row(1, 1, prime + 1)]);
});

void test("100,000 different calls give only the rows of the rank", { timeout: 20_000 }, () => {
  const rows = rowsOf(`
    for (let call = 0; call < 100_000; call += 1) {
      const frame = crapRecorder.enter(1, 41);
      for (let condition = 0; condition < 20; condition += 1) frame.decide(2 * condition + 1, ((call >> condition) & 1) === 0);
      frame.done();
    }`);
  // The numbers below 100,000 have 17 binary digits, so 17 conditions have both outcomes.
  assert.equal(rows.length, 18);
});

void test("two processes with one folder have a file each", () => {
  const folder = newFolder();
  assert.equal(run("crapRecorder.enter(1, 1).done();", [recorder], folder).status, 0);
  assert.equal(run("crapRecorder.enter(1, 1).done();", [recorder], folder).status, 0);
  assert.deepEqual(filesIn(folder), [[row(1, 1)], [row(1, 1)]]);
});

void test("the measured code can replace what the recorder uses", () => {
  const rows = rowsOf(`
    import fs from "node:fs";
    import { syncBuiltinESMExports } from "node:module";
    process.env.CRAP_PATHS = "/absent";
    fs.appendFileSync = () => { throw new Error("replaced"); };
    syncBuiltinESMExports();
    crapRecorder.enter(1, 1).done();`);
  assert.deepEqual(rows, [row(1, 1)]);
});

/** Wants that the recorder ends a program with one line. The program cannot catch this fault. */
function wantFault(program: string, fault: RegExp, modules: readonly string[], folder?: string): void {
  const { status, stdout, stderr } = run(program, modules, folder);
  assert.deepEqual({ status, stdout }, { status: 1, stdout: "" }, stderr);
  assert.match(stderr, /^crap recorder: .*\n$/u);
  assert.match(stderr, fault);
}

for (const [call, fault] of [
  ["crapRecorder.enter(0, 1)", /parameter module: /u],
  ["crapRecorder.enter(1, 0)", /parameter columns: /u],
  ["crapRecorder.enter(1, 3).hit(0)", /parameter column: /u],
  ["crapRecorder.enter(1, 3).hit(3)", /parameter column: /u],
  ["crapRecorder.enter(1, 3).decide(2, false)", /parameter column: /u],
  ["crapRecorder.early(1, 3, 0), crapRecorder.enter(1, 3)", /parameter column: /u],
] as const) {
  void test(`${call} ends the program`, () => {
    wantFault(`try { ${call}; } catch {} console.log("survived");`, fault, [recorder], newFolder());
  });
}

void test("a recorder that cannot write ends the program", () => {
  const program = 'process.exit = () => {}; try { crapRecorder.enter(1, 1).done(); } catch {} console.log("survived");';
  wantFault(program, /CRAP_PATHS/u, [recorder]);
  wantFault(program, /CRAP_PATHS/u, [recorder], "");
  wantFault(program, /\/absent\//u, [recorder], "/absent");
});

/**
 * A program that shows pages without a network. Each path of a site is a page with one of these scripts.
 * "https://a.example" and "https://b.example" are two sites, so Chromium has a process for each.
 */
function pages(scripts: Readonly<Record<string, string>>, program: string): string {
  return `
    import { chromium } from "@playwright/test";
    const scripts = ${JSON.stringify(scripts)};
    const browser = await chromium.launch();
    async function show(page, path) {
      await page.context().route("**/*", async (route) => {
        const script = scripts[new URL(route.request().url()).pathname] ?? "";
        await route.fulfill({ contentType: "text/html", body: "<body><script type=module>" + script + "</script>" });
      });
      page.on("pageerror", (fault) => { console.log(fault); });
      await page.goto("https://a.example" + path);
    }
    // Node.js reads no message of a page in this time. So the calls of the page are complete, but their rows are not here.
    function waitWithoutMessages() {
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 500);
    }
    ${program}`;
}

const inPages = [recorder, chromium];
const later = "setTimeout(() => { crapRecorder.enter(1, 1).done(); }, 100);";

void test("each call of the recorder works in a page", () => {
  const program = 'await show(await browser.newPage(), "/"); await browser.close();';
  assert.deepEqual(rowsOf(pages({ "/": eachCall }, program), inPages), rowsOfEachCall);
});

void test("the recorder also works for the calls of the test in a page, and before the page", () => {
  const rows = rowsOf(pages({}, `
    const page = await browser.newPage();
    await page.addInitScript(() => { crapRecorder.enter(1, 1).done(); });
    await show(page, "/");
    await page.evaluate(() => { crapRecorder.enter(2, 1).done(); });
    crapRecorder.enter(3, 1).done();
    await browser.close();`), inPages);
  assert.deepEqual(rows, [row(1, 1), row(2, 1), row(3, 1)]);
});

for (const [name, end] of [
  ["page", "await page.close();"],
  ["page of a context", "await second.close();"],
  ["context", "await context.close();"],
  ["context of a page", "await page.context().close();"],
  ["browser", "await browser.close();"],
] as const) {
  void test(`a ${name} that closes at once loses no row`, () => {
    // "exit" shows that the rows are in the file before the end of "close".
    const rows = rowsOf(pages({ "/": "setTimeout(() => { for (let n = 1; n <= 3000; n += 1) crapRecorder.enter(n, 1).done(); }, 100);" }, `
      const page = await browser.newPage();
      const context = await browser.newContext();
      const second = await context.newPage();
      await show(${/second|await context/u.test(end) ? "second" : "page"}, "/");
      waitWithoutMessages();
      ${end}
      process.exit(0);`), inPages);
    assert.deepEqual(rows, Array.from({ length: 3000 }, (_, index) => row(index + 1, 1)));
  });
}

void test("a page that reloads itself at once loses no row", () => {
  const script = `
    if (sessionStorage.getItem("isSecond") === null) {
      sessionStorage.setItem("isSecond", "");
      crapRecorder.enter(1, 1).done();
      location.reload();
    } else {
      crapRecorder.enter(2, 1).done();
      document.title = "second";
    }`;
  const rows = rowsOf(pages({ "/": script }, `
    const page = await browser.newPage();
    await show(page, "/");
    await page.waitForFunction(() => document.title === "second");
    await page.close();
    await browser.close();`), inPages);
  assert.deepEqual(rows, [row(1, 1), row(2, 1)]);
});

void test("a page that Playwright reloads, or that goes to another page, loses no row", () => {
  const scripts = { "/": later, "/next": "crapRecorder.enter(2, 1).done(); location.href = 'https://b.example/last';", "/last": "crapRecorder.enter(3, 1).done();" };
  const rows = rowsOf(pages(scripts, `
    const page = await browser.newPage();
    await show(page, "/");
    waitWithoutMessages();
    await page.reload();
    const last = page.waitForURL("https://b.example/last");
    await page.goto("https://a.example/next").catch(() => {});
    await last;
    await browser.close();`), inPages);
  assert.deepEqual(rows, [row(1, 1), row(2, 1), row(3, 1)]);
});

void test("a new window that closes itself at once, and a frame, lose no row", () => {
  const scripts = {
    "/": "crapRecorder.enter(1, 1).done(); document.body.append(Object.assign(document.createElement('iframe'), { src: 'https://b.example/frame' }));",
    "/frame": "crapRecorder.enter(2, 1).done();",
    "/window": "crapRecorder.enter(3, 1).done(); window.close();",
  };
  const rows = rowsOf(pages(scripts, `
    const page = await browser.newPage();
    await show(page, "/");
    const opened = page.waitForEvent("popup");
    await page.evaluate(() => { window.open("/window"); });
    const window = await opened;
    if (!window.isClosed()) await window.waitForEvent("close");
    await browser.close();`), inPages);
  assert.deepEqual(rows, [row(1, 1), row(2, 1), row(3, 1)]);
});

void test("two pages at the same time have their own counts, and one file", () => {
  const script = `
    crapRecorder.early(1, 1);
    const frame = crapRecorder.enter(1, 4);
    frame.hit(location.pathname === "/one" ? 2 : 3);
    setTimeout(() => { frame.done(); }, 100);`;
  const rows = rowsOf(pages({ "/one": script, "/two": script }, `
    const [one, two, again] = await Promise.all([browser.newPage(), browser.newPage(), browser.newPage()]);
    await Promise.all([show(one, "/one"), show(two, "/two"), show(again, "/two")]);
    waitWithoutMessages();
    await Promise.all([one.close(), two.close(), again.close()]);
    await browser.close();`), inPages);
  // Two pages have the same path, so its second row does not add to the rank.
  assert.deepEqual(rows.toSorted(), [row(1, 1, 1, 0, 1), row(1, 1, 1, 1, 0)]);
});

void test("a fault of the recorder in a page ends the program", () => {
  const program = 'await show(await browser.newPage(), "/"); await browser.close(); console.log("survived");';
  wantFault(pages({ "/": "crapRecorder.enter(1, 1).hit(1);" }, program), /parameter column: /u, inPages, newFolder());
  wantFault(pages({ "/": "crapRecorder.enter(1, 1).done();" }, program), /\/absent\//u, inPages, "/absent");
});
