import assert from "node:assert/strict";
import { test } from "node:test";
import { nameOf, programLines, timeOf } from "../lib/all-logs.ts";

void test("a line of a program has no prefix of Kubernetes, and its parts are one line again", () => {
  const log = [
    "2026-12-26T14:00:00.1Z stdout F first line",
    "2026-12-26T14:00:00.2Z stdout P a long ",
    "2026-12-26T14:00:00.3Z stdout P line in ",
    "2026-12-26T14:00:00.4Z stdout F three parts",
    "2026-12-26T14:00:00.5Z stderr F ",
    "2026-12-26T14:00:00.6Z stderr F last line",
    "",
  ].join("\n");
  assert.deepEqual(programLines(log), ["first line", "a long line in three parts", "", "last line"]);
});

void test("the start of a line whose end is not there yet counts as a line", () => {
  assert.deepEqual(programLines("2026-12-26T14:00:00Z stdout F done\n2026-12-26T14:00:01Z stdout P not do"), ["done", "not do"]);
  assert.deepEqual(programLines("no line of Kubernetes"), []);
});

void test("the pod and the container are in the path of each log file", () => {
  assert.deepEqual(nameOf("pods/f2_mta-in-0_c28c/mta-in/0.log"), { pod: "f2_mta-in-0_c28c", container: "mta-in" });
  assert.deepEqual(nameOf("f2-kept/f2_mta-in-0_c28c.log-filter.1234"), { pod: "f2_mta-in-0_c28c", container: "log-filter" });
  assert.deepEqual(nameOf("other"), { pod: "", container: "" });
});

void test("each name for the time of a line counts, and a line without a time has none", () => {
  const time = "2026-12-26T14:00:00Z";
  for (const name of ["time", "timestamp", "start_time"]) {
    assert.equal(timeOf(JSON.stringify({ [name]: time })), time);
  }
  assert.equal(timeOf(JSON.stringify({ start_time: "later", timestamp: "then", time })), time);
  for (const line of ["postfix/smtpd[7]: connect", "{}", '{"time":1766757600}']) {
    assert.equal(timeOf(line), "");
  }
});
