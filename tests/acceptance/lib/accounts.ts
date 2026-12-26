import { createHmac, randomBytes, randomUUID } from "node:crypto";
import { readSecret, system } from "./system.ts";

/** An account of the optional identity provider. */
export interface Account {
  readonly name: string;
  readonly password: string;
  /** Known after the first login. */
  oneTimeSecret?: string;
  /** The provider takes each code only once. */
  lastStep?: number;
}

const base = `https://${system.loginHost}`;
const stepSeconds = 30;

async function adminToken(): Promise<string> {
  const body = new URLSearchParams({
    grant_type: "password",
    client_id: "admin-cli",
    username: await readSecret("keycloak-temporary-account", "username"),
    password: await readSecret("keycloak-temporary-account", "password"),
  });
  const answer = await fetch(`${base}/realms/master/protocol/openid-connect/token`, { method: "POST", body });
  if (!answer.ok) {
    throw new Error(`The temporary account cannot log in: ${answer.status}`);
  }
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- RFC 6749, section 5.1.
  return ((await answer.json()) as { access_token: string }).access_token;
}

/** Calls the administration API of the provider for the realm `f2`. */
export async function provider(path: string, method = "GET", body?: unknown): Promise<Response> {
  const answer = await fetch(`${base}/admin/realms/f2${path}`, {
    method,
    headers: { authorization: `Bearer ${await adminToken()}`, "content-type": "application/json" },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  if (!answer.ok) {
    throw new Error(`${method} ${path}: ${answer.status} ${await answer.text()}`);
  }
  return answer;
}

/** Creates a named account. Without the group, it does not have the role Administrator. */
export async function createAccount(options: { readonly administrator: boolean }): Promise<Account> {
  const account: Account = { name: `test-${randomUUID()}`, password: randomBytes(18).toString("base64url") };
  await provider("/users", "POST", {
    username: account.name,
    enabled: true,
    firstName: "Test",
    lastName: "Account",
    email: `${account.name}@admin.example`,
    groups: options.administrator ? ["Administrators"] : [],
    credentials: [{ type: "password", value: account.password, temporary: false }],
  });
  return account;
}

/** One-time code of RFC 6238 for a step of 30 seconds. */
function codeOf(secret: string, step: number): string {
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(step));
  const digest = createHmac("sha1", secret).update(counter).digest();
  const offset = digest.readUInt8(digest.length - 1) % 16;
  const value = digest.readUInt32BE(offset) % 2 ** 31;
  return String(value % 1_000_000).padStart(6, "0");
}

/** The next code that the provider has not seen. It also takes the code of the next step, so this rarely waits. */
export async function nextCode(account: Account): Promise<string> {
  if (account.oneTimeSecret === undefined) {
    throw new Error("the account has no one-time code yet");
  }
  const now = Math.floor(Date.now() / 1000 / stepSeconds);
  const step = Math.max(now, (account.lastStep ?? 0) + 1);
  account.lastStep = step;
  const early = (step - 1) * stepSeconds * 1000 - Date.now();
  if (early > 0) {
    const { promise, resolve } = Promise.withResolvers<void>();
    setTimeout(resolve, early);
    await promise;
  }
  return codeOf(account.oneTimeSecret, step);
}
