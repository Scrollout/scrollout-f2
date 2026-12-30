import assert from "node:assert/strict";
import { test } from "node:test";
import { retryWaits } from "../lib/retry-waits.ts";

void test("the waits of a retry are random and grow up to the longest one", () => {
  const waits = Array.from({ length: 200 }, () => retryWaits(100, 1000));
  const longestAt = (place: number): number => Math.max(...waits.map((list) => list[place] ?? Number.NaN));
  assert.ok(longestAt(0) > 80 && longestAt(0) <= 100);
  assert.ok(longestAt(1) > 160 && longestAt(1) <= 200);
  assert.ok(longestAt(50) > 800 && longestAt(50) <= 1000);
  assert.ok(new Set(waits.map((list) => list[50])).size > 100);
});

// Playwright repeats the last wait of the list.
void test("the list of waits is longer than the longest time limit of a test", () => {
  const sum = retryWaits().reduce((total, wait) => total + wait, 0);
  assert.ok(sum > 120_000, `only ${sum} ms`);
});
