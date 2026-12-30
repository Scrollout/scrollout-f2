import { readdir, stat } from "node:fs/promises";
import { join } from "node:path";

/** The path of each file in the folder and below it. A file with several names (hard links) is there once, with its first name. */
export async function filesOnce(folder: string): Promise<string[]> {
  const entries = await readdir(folder, { recursive: true, withFileTypes: true });
  const paths = entries.filter((entry) => entry.isFile()).map((entry) => join(entry.parentPath, entry.name).slice(folder.length + 1)).toSorted();
  const numbers = await Promise.all(paths.map(async (path) => (await stat(join(folder, path))).ino));
  return paths.filter((_, index) => numbers.indexOf(numbers[index] ?? 0) === index);
}
