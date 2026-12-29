import { appendFile, readFile } from "node:fs/promises";
import { kubectl } from "./system.ts";

/** Outside the repository, only in the container of the test runner. All parts of one run write to it, and run.sh empties it. */
const record = "/tmp/f2-used-secrets";

/** A shorter value also stands in a log by accident, e.g. as a part of a number. */
const shortest = 16;

/** Records passwords, tokens, cookies and codes that a test uses. The part `logs` then looks for them in all logs (SC-010). */
export async function rememberSecrets(...values: readonly string[]): Promise<void> {
  const short = values.filter((value) => value.length < shortest);
  if (short.length > 0) {
    throw new Error(`${short.length} secrets are too short to look for`);
  }
  await appendFile(record, values.map((value) => `${JSON.stringify(value)}\n`).join(""), { mode: 0o600 });
}

/** Records each text value in the answer of the token endpoint (RFC 6749, section 5.1), and gives the answer back. */
export async function rememberTokens(answer: Response): Promise<Response> {
  if (answer.ok) {
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- RFC 6749, section 5.1.
    const values = (await answer.clone().json()) as Record<string, unknown>;
    const tokens = ["access_token", "refresh_token", "id_token"].map((name) => values[name]);
    await rememberSecrets(...tokens.filter((token) => typeof token === "string"));
  }
  return answer;
}

/** All secrets that the parts of this run have used. */
export async function usedSecrets(): Promise<string[]> {
  const lines = (await readFile(record, "utf8")).split("\n").filter((line) => line !== "");
  return [...new Set(lines.map((line) => String(JSON.parse(line))))];
}

/** The secrets that the installation created, and the private keys. */
export async function installedSecrets(): Promise<string[]> {
  interface Secret {
    readonly type: string;
    readonly data?: Readonly<Record<string, string>>;
  }
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- format of the Kubernetes API.
  const { items } = JSON.parse(await kubectl(["get", "secrets", "--output", "json"])) as { items: Secret[] };
  return items
    .filter(({ type }) => type !== "helm.sh/release.v1")
    .flatMap(({ data }) => Object.entries(data ?? {}))
    .filter(([key]) => !key.endsWith(".crt") && key !== "username")
    // A key has several lines, and a log can have one of them.
    .flatMap(([, value]) => Buffer.from(value, "base64").toString("utf8").split("\n"))
    .filter((line) => line.length >= shortest && !line.startsWith("-----"));
}
