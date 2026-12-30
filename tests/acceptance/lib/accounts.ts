import { createHmac, randomBytes, randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { rememberSecrets, rememberTokens } from "./secrets.ts";
import { readSecret, system } from "./system.ts";

/** An account of the optional identity provider. */
export interface Account {
  readonly name: string;
  readonly password: string;
  /** Known after the first login. */
  oneTimeSecret?: string;
  /** The provider takes each code only once. */
  lastStep?: number;
  lastCode?: string;
}

const base = `https://${system.loginHost}`;

/** The account that the installation created. */
export async function temporaryAccount(): Promise<Account> {
  return {
    name: await readSecret("keycloak-temporary-account", "username"),
    password: await readSecret("keycloak-temporary-account", "password"),
  };
}

/** Logs an account of the realm `master` in at the administration API. */
export async function logInToProvider(account: Account): Promise<Response> {
  const body = new URLSearchParams({
    grant_type: "password",
    client_id: "admin-cli",
    username: account.name,
    password: account.password,
  });
  await rememberSecrets(account.password);
  return await rememberTokens(await fetch(`${base}/realms/master/protocol/openid-connect/token`, { method: "POST", body }));
}

async function adminToken(account: Account): Promise<string> {
  const answer = await logInToProvider(account);
  if (!answer.ok) {
    throw new Error(`The temporary account cannot log in: ${answer.status}`);
  }
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- RFC 6749, section 5.1.
  return ((await answer.json()) as { access_token: string }).access_token;
}

interface ProviderOptions {
  readonly realm?: "f2" | "master";
  /** The temporary account, if absent. */
  readonly as?: Account;
}

/** Calls the administration API of the provider for the realm `f2`. */
export async function provider(
  path: string,
  method = "GET",
  body?: unknown,
  options: ProviderOptions = {},
): Promise<Response> {
  const token = await adminToken(options.as ?? (await temporaryAccount()));
  const answer = await fetch(`${base}/admin/realms/${options.realm ?? "f2"}${path}`, {
    method,
    headers: { authorization: `Bearer ${token}`, "content-type": "application/json" },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
  if (!answer.ok) {
    throw new Error(`${method} ${path}: ${answer.status} ${await answer.text()}`);
  }
  return answer;
}

/** Creates a named account. Without the group, it does not have the role Administrator. */
export async function createAccount(options: {
  readonly administrator: boolean;
  readonly as?: Account;
}): Promise<Account> {
  const account: Account = { name: `test-${randomUUID()}`, password: randomBytes(18).toString("base64url") };
  void await provider("/users", "POST", {
    username: account.name,
    enabled: true,
    firstName: "Test",
    lastName: "Account",
    email: `${account.name}@admin.example`,
    groups: options.administrator ? ["Administrators"] : [],
    credentials: [{ type: "password", value: account.password, temporary: false }],
  }, options.as === undefined ? {} : { as: options.as });
  return account;
}

/** The ID of an account. The provider also uses it as `sub` in its tokens. */
export async function accountId(account: Account, options: ProviderOptions = {}): Promise<string> {
  const query = new URLSearchParams({ username: account.name, exact: "true" });
  const answer = await provider(`/users?${query.toString()}`, "GET", undefined, options);
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- format of the administration API.
  const [found] = (await answer.json()) as { id: string }[];
  if (found === undefined) {
    throw new Error(`no account ${account.name}`);
  }
  return found.id;
}

export async function removeAccount(account: Account, options: ProviderOptions = {}): Promise<void> {
  void await provider(`/users/${await accountId(account, options)}`, "DELETE", undefined, options);
}

/** Takes the role Administrator away: the account leaves each group. */
export async function removeRole(account: Account): Promise<void> {
  const user = `/users/${await accountId(account)}`;
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- format of the administration API.
  const groups = (await (await provider(`${user}/groups`)).json()) as { id: string }[];
  void await Promise.all(groups.map(async (group) => await provider(`${user}/groups/${group.id}`, "DELETE")));
}

/**
 * A second account like the temporary one: in the realm `master`, with all rights there.
 * A test can remove it. The real temporary account must stay, because all tests need it.
 */
export async function createSecondTemporaryAccount(): Promise<Account> {
  const account: Account = { name: `temporary-${randomUUID()}`, password: randomBytes(32).toString("base64url") };
  const master = { realm: "master" } as const;
  void await provider("/users", "POST", {
    username: account.name,
    enabled: true,
    credentials: [{ type: "password", value: account.password, temporary: false }],
  }, master);
  const role: unknown = await (await provider("/roles/admin", "GET", undefined, master)).json();
  void await provider(`/users/${await accountId(account, master)}/role-mappings/realm`, "POST", [role], master);
  return account;
}

/** One-time code of RFC 6238 for a step of 30 seconds. */
function codeOf(secret: string, step: number): string {
  const counter = Buffer.alloc(8);
  void counter.writeBigUInt64BE(BigInt(step));
  const digest = createHmac("sha1", secret).update(counter).digest();
  const offset = digest.readUInt8(digest.length - 1) % 16;
  const value = digest.readUInt32BE(offset) % 2 ** 31;
  return String(value % 1_000_000).padStart(6, "0");
}

/** The next code that the provider has not seen. It also takes the code of the next step, so this rarely waits. */
export async function nextCode(account: Account): Promise<string> {
  const stepSeconds = 30;
  if (account.oneTimeSecret === undefined) {
    throw new Error("the account has no one-time code yet");
  }
  const now = Math.floor(Date.now() / 1000 / stepSeconds);
  const step = Math.max(now, (account.lastStep ?? 0) + 1);
  account.lastStep = step;
  const early = (step - 1) * stepSeconds * 1000 - Date.now();
  if (early > 0) {
    await sleep(early);
  }
  account.lastCode = codeOf(account.oneTimeSecret, step);
  return account.lastCode;
}
