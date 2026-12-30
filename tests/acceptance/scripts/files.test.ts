import assert from "node:assert/strict";
import { link, mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { filesOnce } from "../lib/files.ts";

void test("a file with two names is there once, and a file with the same text is another one", async () => {
  const folder = await mkdtemp(join(tmpdir(), "f2-files-"));
  const [pods, kept] = [join(folder, "pods"), join(folder, "f2-kept")];
  try {
    await mkdir(pods);
    await mkdir(kept);
    await writeFile(join(pods, "0.log"), "one line");
    await link(join(pods, "0.log"), join(kept, "postgresql.1"));
    await writeFile(join(kept, "postgresql.2"), "one line");
    assert.deepEqual(await filesOnce(folder), ["f2-kept/postgresql.1", "f2-kept/postgresql.2"]);
  } finally {
    await rm(folder, { recursive: true });
  }
});
