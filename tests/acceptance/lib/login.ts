import { createHash, randomBytes } from "node:crypto";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import type { Page } from "@playwright/test";
import { nextCode, type Account } from "./accounts.ts";
import { openPage } from "./pages.ts";
import { rememberSecrets, rememberTokens } from "./secrets.ts";
import { system } from "./system.ts";

/** Fills the first page of the provider. */
export async function fillPassword(page: Page, account: Account, password = account.password): Promise<void> {
  await rememberSecrets(password);
  await page.getByLabel("Username").fill(account.name);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Sign In" }).click();
}

/** Fills the pages of the provider: password, then the one-time code. At the first login, it sets up the code. */
export async function fillLogin(page: Page, account: Account): Promise<void> {
  await fillPassword(page, account);
  await fillCode(page, account);
}

/** Fills the page for the one-time code. At the first login, it sets up the code. */
export async function fillCode(page: Page, account: Account): Promise<void> {
  if (account.oneTimeSecret === undefined) {
    account.oneTimeSecret = await page.locator("#totpSecret").inputValue();
    await rememberSecrets(account.oneTimeSecret);
    await page.getByLabel("Device Name").fill("acceptance test");
  }
  await page.getByLabel("One-time code").fill(await nextCode(account));
  await page.getByRole("button", { name: /Submit|Sign In/u }).click();
}

const client = "settings-api-client";
export const endpoint = `https://${system.loginHost}/realms/f2/protocol/openid-connect`;

export function challengeOf(verifier: string): string {
  return createHash("sha256").update(verifier).digest("base64url");
}

/** The address that a program opens in the browser. A parameter with an empty value is left out. */
export function authorizationUrl(redirect: string, changes: Readonly<Record<string, string>> = {}): string {
  const query = new URLSearchParams({
    client_id: client,
    response_type: "code",
    scope: "openid",
    redirect_uri: redirect,
    state: randomBytes(16).toString("base64url"),
    code_challenge: challengeOf(randomBytes(32).toString("base64url")),
    code_challenge_method: "S256",
    ...changes,
  });
  for (const [name, value] of Object.entries(changes)) {
    if (value === "") {
      query.delete(name);
    }
  }
  return `${endpoint}/auth?${query.toString()}`;
}

/** The answer of the provider to a program, before it asks for its token. */
export interface Grant {
  readonly redirect: string;
  readonly code: string;
  readonly verifier: string;
}

/** Waits on this machine for the answer of the provider, as a command-line program does (RFC 8252). */
async function listen(): Promise<{ redirect: string; code: Promise<string> }> {
  const answer = Promise.withResolvers<string>();
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    if (url.pathname !== "/callback") {
      void response.writeHead(404).end();
      return;
    }
    void response.end("You can close this page.");
    void server.close();
    const code = url.searchParams.get("code");
    if (code === null) {
      answer.reject(new Error(url.searchParams.get("error") ?? "no code"));
    } else {
      answer.resolve(code);
    }
  });
  const ready = Promise.withResolvers<void>();
  void server.listen(0, "127.0.0.1", ready.resolve);
  await ready.promise;
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- a TCP server always has this type of address.
  const { port } = server.address() as AddressInfo;
  return { redirect: `http://127.0.0.1:${port}/callback`, code: answer.promise };
}

/** Logs in for `settings-api-client` through the browser. `fill` fills the pages for the password and the code. */
export async function authorize(page: Page, account: Account, fill = fillLogin): Promise<Grant> {
  const { redirect, code } = await listen();
  const verifier = randomBytes(32).toString("base64url");
  await openPage(page, authorizationUrl(redirect, { code_challenge: challengeOf(verifier) }));
  await fill(page, account);
  const consent = page.getByRole("button", { name: "Yes" });
  await consent.or(page.getByText("You can close this page.")).waitFor();
  if (await consent.isVisible()) {
    await consent.click();
  }
  const grant = { redirect, code: await code, verifier };
  await rememberSecrets(grant.code, verifier);
  return grant;
}

/** Asks for the tokens of a login. */
export async function exchange(grant: Grant): Promise<Response> {
  const answer = await fetch(`${endpoint}/token`, {
    method: "POST",
    body: new URLSearchParams({
      grant_type: "authorization_code",
      client_id: client,
      code: grant.code,
      redirect_uri: grant.redirect,
      code_verifier: grant.verifier,
    }),
  });
  return await rememberTokens(answer);
}

/** Gets an access token for the settings API through the browser, as a script of an administrator does. */
export async function apiToken(page: Page, account: Account): Promise<string> {
  const answer = await exchange(await authorize(page, account));
  if (!answer.ok) {
    throw new Error(`no token: ${answer.status} ${await answer.text()}`);
  }
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- RFC 6749, section 5.1.
  return ((await answer.json()) as { access_token: string }).access_token;
}
