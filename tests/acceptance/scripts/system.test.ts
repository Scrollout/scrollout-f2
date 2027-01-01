import assert from "node:assert/strict";
import { test } from "node:test";
import { run } from "../lib/system.ts";

/** Runs a program of Node.js. */
async function runScript(script: string, options?: Parameters<typeof run>[2]): Promise<string> {
  return await run(process.execPath, ["--eval", script], options);
}

void test("a program gets the input, and the answer is its output", async () => {
  assert.equal(await runScript("console.log('hello')"), "hello\n");
  assert.equal(await runScript("process.stdin.pipe(process.stdout)", { input: "some text" }), "some text");
  // Without an input, the program sees its end at once.
  assert.equal(await runScript("process.stdin.on('end', () => console.log('end')).resume()"), "end\n");
});

void test("a failed program is an error with all its output", async () => {
  await assert.rejects(runScript("console.log('some'); console.error('fault'); process.exitCode = 3"), ({ message }: Error) => {
    assert.ok(message.endsWith("\nsome\nfault\n"), message);
    return true;
  });
  await assert.rejects(runScript("setTimeout(() => {}, 60_000)", { timeout: 100 }));
});
