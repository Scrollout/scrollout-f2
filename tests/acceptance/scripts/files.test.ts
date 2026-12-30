import assert from "node:assert/strict";
import { link, mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { gzipSync } from "node:zlib";
import { filesOnce, logsOnce } from "../lib/files.ts";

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

/** Gives a folder with an empty folder for the logs of a pod, and one for the kept files. */
async function logFolder(): Promise<{ folder: string; pod: string; kept: string }> {
  const folder = await mkdtemp(join(tmpdir(), "f2-logs-once-"));
  const [pod, kept] = [join(folder, "pods", "f2_mta-in-0_1", "mta-in"), join(folder, "f2-kept")];
  void await mkdir(pod, { recursive: true });
  await mkdir(kept);
  return { folder, pod, kept };
}

void test("a compressed log with two names is there once, with its text", async () => {
  const { folder, pod, kept } = await logFolder();
  try {
    await writeFile(join(pod, "0.log.20261231-010000.gz"), gzipSync("one line\n"));
    await link(join(pod, "0.log.20261231-010000.gz"), join(kept, "f2_mta-in-0_1.mta-in.1"));
    assert.deepEqual(await logsOnce(folder), [{ path: "f2-kept/f2_mta-in-0_1.mta-in.1", text: "one line\n" }]);
  } finally {
    await rm(folder, { recursive: true });
  }
});

void test("a compressed log of a removed pod has no .gz in its name, and its text is there", async () => {
  const { folder, kept } = await logFolder();
  try {
    await writeFile(join(kept, "f2_mta-in-0_1.mta-in.1"), gzipSync("one line\n"));
    assert.deepEqual(await logsOnce(folder), [{ path: "f2-kept/f2_mta-in-0_1.mta-in.1", text: "one line\n" }]);
  } finally {
    await rm(folder, { recursive: true });
  }
});

void test("a log that Kubernetes compressed after its second link is there once", async () => {
  const { folder, pod, kept } = await logFolder();
  try {
    await writeFile(join(kept, "f2_mta-in-0_1.mta-in.1"), "one line\n");
    await writeFile(join(pod, "0.log.20261231-010000.gz"), gzipSync("one line\n"));
    await writeFile(join(pod, "0.log"), "next line\n");
    assert.deepEqual(await logsOnce(folder), [
      { path: "f2-kept/f2_mta-in-0_1.mta-in.1", text: "one line\n" },
      { path: "pods/f2_mta-in-0_1/mta-in/0.log", text: "next line\n" },
    ]);
  } finally {
    await rm(folder, { recursive: true });
  }
});
