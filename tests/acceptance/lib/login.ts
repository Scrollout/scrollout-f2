import { createHash, randomBytes } from "node:crypto";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import type { Page } from "@playwright/test";
import { nextCode, type Account } from "./accounts.ts";
import { system } from "./system.ts";

/** Fills the pages of the provider: password, then the one-time code. At the first login, it sets up the code. */
export async function fillLogin(page: Page, account: Account): Promise<void> {
  await page.getByLabel("Username").fill(account.name);
  await page.getByLabel("Password", { exact: true }).fill(account.password);
  await page.getByRole("button", { name: "Sign In" }).click();
  if (account.oneTimeSecret === undefined) {
    account.oneTimeSecret = await page.locator("#totpSecret").inputValue();
    await page.getByLabel("Device Name").fill("acceptance test");
  }
  await page.getByLabel("One-time code").fill(await nextCode(account));
  await page.getByRole("button", { name: /Submit|Sign In/u }).click();
}

const client = "settings-api-client";
const endpoint = `https://${system.loginHost}/realms/f2/protocol/openid-connect`;

/** Waits on this machine for the answer of the provider, as a command-line program does (RFC 8252). */
async function listen(): Promise<{ redirect: string; code: Promise<string> }> {
  const answer = Promise.withResolvers<string>();
  const server = createServer((request, response) => {
    const url = new URL(request.url ?? "/", "http://127.0.0.1");
    if (url.pathname !== "/callback") {
      response.writeHead(404).end();
      return;
    }
    response.end("You can close this page.");
    server.close();
    const code = url.searchParams.get("code");
    if (code === null) {
      answer.reject(new Error(url.searchParams.get("error") ?? "no code"));
    } else {
      answer.resolve(code);
    }
  });
  const ready = Promise.withResolvers<void>();
  server.listen(0, "127.0.0.1", ready.resolve);
  await ready.promise;
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- a TCP server always has this type of address.
  const { port } = server.address() as AddressInfo;
  return { redirect: `http://127.0.0.1:${port}/callback`, code: answer.promise };
}

/** Gets an access token for the settings API through the browser, as a script of an administrator does. */
export async function apiToken(page: Page, account: Account): Promise<string> {
  const { redirect, code } = await listen();
  const verifier = randomBytes(32).toString("base64url");
  const query = new URLSearchParams({
    client_id: client,
    response_type: "code",
    scope: "openid",
    redirect_uri: redirect,
    state: randomBytes(16).toString("base64url"),
    code_challenge: createHash("sha256").update(verifier).digest("base64url"),
    code_challenge_method: "S256",
  });
  await page.goto(`${endpoint}/auth?${query.toString()}`);
  await fillLogin(page, account);
  const consent = page.getByRole("button", { name: "Yes" });
  await consent.or(page.getByText("You can close this page.")).waitFor();
  if (await consent.isVisible()) {
    await consent.click();
  }
  const answer = await fetch(`${endpoint}/token`, {
    method: "POST",
    body: new URLSearchParams({
      grant_type: "authorization_code",
      client_id: client,
      code: await code,
      redirect_uri: redirect,
      code_verifier: verifier,
    }),
  });
  if (!answer.ok) {
    throw new Error(`no token: ${answer.status} ${await answer.text()}`);
  }
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- RFC 6749, section 5.1.
  return ((await answer.json()) as { access_token: string }).access_token;
}
