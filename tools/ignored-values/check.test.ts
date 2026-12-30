import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const folder = import.meta.dirname;

function check(...projects: readonly string[]) {
  const names = projects.map((name) => `testdata/${name}`);
  return spawnSync(process.execPath, ["check.ts", ...names], { cwd: folder, encoding: "utf8" });
}

/** The places that the marks in an example name, one for each report. */
function marked(file: string): string[] {
  const lines = readFileSync(`${folder}/${file}`, "utf8").split("\n");
  return lines.flatMap((line, index) => {
    const mark = /\/\/ reported( twice)?$/u.exec(line);
    const place = `${file}:${index + 1}`;
    if (mark === null) {
      return [];
    }
    return mark[1] === undefined ? [place] : [place, place];
  });
}

/** The file and the line of each report. */
function reported(output: string): string[] {
  return output.split("\n").flatMap((line) => /^(?<place>[^:]+:\d+):\d+: /u.exec(line)?.groups?.["place"] ?? []);
}

void test("each ignored value is reported, and nothing else", () => {
  const { status, stderr } = check("calls");
  const wanted = [...marked("testdata/calls/calls.ts"), ...marked("testdata/calls/script.js")];
  assert.deepEqual(reported(stderr).toSorted(), wanted.toSorted(), stderr);
  assert.equal(status, 1);
});

void test("a run that checks no file fails", () => {
  assert.match(check("empty").stderr, /testdata\/empty: no file/u);
  assert.equal(check("empty").status, 1);
  assert.match(check().stderr, /no project/u);
  assert.equal(check().status, 1);
  assert.notEqual(check("absent").status, 0);
});

void test("a call without a known type is reported", () => {
  const { status, stderr } = check("fault");
  assert.deepEqual(reported(stderr), ["testdata/fault/fault.ts:3"]);
  assert.equal(status, 1);
});
