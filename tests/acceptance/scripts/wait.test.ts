import assert from "node:assert/strict";
import { mock, test } from "node:test";
import { Backoff } from "../../../admin-ui/static/wait.js";

function nextOf(waits: Backoff, count: number): number[] {
  return Array.from({ length: count }, () => waits.next());
}

void test("the limit of the waits doubles up to the longest one, and starts again after a reset", () => {
  const random = mock.method(Math, "random", () => 1);
  const waits = new Backoff(1000, 5000);
  assert.deepEqual(nextOf(waits, 5), [1000, 2000, 4000, 5000, 5000]);
  waits.reset();
  assert.deepEqual(nextOf(waits, 2), [1000, 2000]);
  random.mock.restore();
});

void test("each wait is random between 0 and the limit", () => {
  const waits = Array.from({ length: 1000 }, () => new Backoff(1000, 5000).next());
  assert.ok(waits.every((wait) => wait >= 0 && wait <= 1000));
  assert.ok(Math.min(...waits) < 200);
  assert.ok(Math.max(...waits) > 800);
});
