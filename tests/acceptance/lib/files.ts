import { readdir, readFile, stat } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";
import { gunzip } from "node:zlib";

/** One log below a folder. */
export interface LogText {
  /** The path in the folder. */
  readonly path: string;
  readonly text: string;
}

/** The path of each file in the folder and below it. A file with several names (hard links) is there once, with its first name. */
export async function filesOnce(folder: string): Promise<string[]> {
  const entries = await readdir(folder, { recursive: true, withFileTypes: true });
  const paths = entries.filter((entry) => entry.isFile()).map((entry) => join(entry.parentPath, entry.name).slice(folder.length + 1)).toSorted();
  const numbers = await Promise.all(paths.map(async (path) => (await stat(join(folder, path))).ino));
  return paths.filter((_, index) => numbers.indexOf(numbers[index] ?? 0) === index);
}

/** Reads a log, also a compressed one. A link to a compressed file can have a name without `.gz`, so the content decides. */
async function readLog(folder: string, path: string): Promise<LogText & { readonly isCompressed: boolean }> {
  const content = await readFile(join(folder, path));
  // Each gzip file starts with these two bytes (RFC 1952, section 2.3.1).
  const isCompressed = content[0] === 0x1F && content[1] === 0x8B;
  return { path, text: (isCompressed ? await promisify(gunzip)(content) : content).toString("utf8"), isCompressed };
}

/**
 * The text of each log in the folder and below it, once. Kubernetes compresses an older log into a new file and deletes the old one.
 * If the old one has a second name, both files are there. Then only the old one counts.
 */
export async function logsOnce(folder: string): Promise<LogText[]> {
  const logs = await Promise.all((await filesOnce(folder)).map(async (path) => await readLog(folder, path)));
  const plainTexts = new Set(logs.filter((log) => !log.isCompressed).map((log) => log.text));
  return logs.filter((log) => !log.isCompressed || !plainTexts.has(log.text)).map(({ path, text }) => ({ path, text }));
}
