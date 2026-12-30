/** The messages of the public collections. `run.sh` downloads them. */
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import type { Message } from "./mail-path.ts";

/** One character for each byte, lines with CRLF, and without the line of a mail file. */
function message(name: string, content: string): Message {
  return { name, text: content.replace(/^From .*\r?\n/u, "").replaceAll(/\r?\n/gu, "\r\n"), levels: [1, 5, 10] };
}

/** A folder has one file for each message. A file `.mail` has the messages of one month. */
export function collections(root: string): Message[] {
  const messages: Message[] = [];
  for (const entry of readdirSync(root, { recursive: true, withFileTypes: true })) {
    if (!entry.isFile() || entry.name === "cmds") {
      continue;
    }
    const path = join(entry.parentPath, entry.name);
    const name = path.slice(root.length + 1);
    const content = readFileSync(path, "latin1");
    if (entry.name.endsWith(".mail")) {
      const parts = content.split(/^(?=From \S+ +\w{3} \w{3} [ \d]\d \d\d:\d\d:\d\d \d{4}$)/mu).filter((part) => part.trim() !== "");
      void messages.push(...parts.map((part, index) => message(`${name}/${index + 1}`, part)));
    } else {
      void messages.push(message(name, content));
    }
  }
  return messages.toSorted((one, other) => (one.name < other.name ? -1 : 1));
}
