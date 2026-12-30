import { randomBytes } from "node:crypto";
import { expect } from "@playwright/test";
import { kubectl, type Part } from "./system.ts";

/** One line of a log, e.g. `{"time":"2026-12-26T14:00:00Z","result":"success"}`. */
export type LogLine = Readonly<Record<string, unknown>>;

/** The JSON object of a line. A line of another format gives nothing. */
export function parse(line: string): LogLine[] {
  try {
    const value: unknown = JSON.parse(line);
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- an object of JSON has text keys.
    return typeof value === "object" && value !== null ? [value as LogLine] : [];
  } catch {
    // E.g. a line of the platform before the start of the program.
    return [];
  }
}

/** The text lines that a part wrote in the last minutes. Postfix and Rspamd write no JSON. */
export async function textLines(part: Part): Promise<string[]> {
  return (await kubectl(["logs", "--selector", `app=${part}`, "--tail=-1", "--since=15m"])).split("\n");
}

/** The JSON lines that a part wrote in the last minutes. */
export async function logLines(part: Part): Promise<LogLine[]> {
  return (await textLines(part)).flatMap((line) => parse(line));
}

/** The lines of the admin proxy in the last minutes, one for each request. */
export async function proxyLines(): Promise<LogLine[]> {
  const admin = "gateway.envoyproxy.io/owning-gateway-name=admin";
  const place = ["--namespace", "envoy-gateway-system", "--selector", admin, "--container", "envoy"];
  return (await kubectl(["logs", ...place, "--tail=-1", "--since=5m"])).split("\n").flatMap((line) => parse(line));
}

/** The contract names the event of a line, but not its key. So this looks at each value. */
export function isEvent(line: LogLine, event: string): boolean {
  return Object.values(line).includes(event);
}

/** Waits for the first line that fits. */
export async function waitForLine(part: Part, fits: (line: LogLine) => boolean): Promise<LogLine> {
  const found: LogLine[] = [];
  await expect
    .poll(async () => {
      void found.push(...(await logLines(part)).filter((line) => fits(line)));
      return found.length;
    }, { message: `a line in the log of ${part}`, timeout: 10_000 })
    .toBeGreaterThan(0);
  return found[0] ?? {};
}

/** A trace of the test. Each service takes the ID from the header `traceparent` (W3C Trace Context). */
export interface Trace {
  readonly id: string;
  readonly headers: { readonly traceparent: string };
}

export function newTrace(): Trace {
  const id = randomBytes(16).toString("hex");
  return { id, headers: { traceparent: `00-${id}-${randomBytes(8).toString("hex")}-01` } };
}
