// oxlint-disable max-lines -- one part of the acceptance tests is one file.
import { randomBytes, randomUUID } from "node:crypto";
import { setTimeout as sleep } from "node:timers/promises";
import { expect, test, type APIResponse, type Page } from "@playwright/test";
import {
  accountId,
  createAccount,
  createSecondTemporaryAccount,
  logInToProvider,
  nextCode,
  provider,
  removeAccount,
  removeRole,
  temporaryAccount,
  type Account,
} from "./lib/accounts.ts";
import {
  adminUi,
  logIn,
  logInNewAdministrator,
  logOutButton,
  openNewDomain,
  save,
  startLogin,
} from "./lib/admin-ui.ts";
import { apiToken, authorizationUrl, authorize, endpoint, exchange, fillCode, fillPassword } from "./lib/login.ts";
import { isEvent, logLines, newTrace, waitForLine } from "./lib/logs.ts";
import { openPage } from "./lib/pages.ts";
import { administratorApi, expectProblem, SettingsApi } from "./lib/settings-api.ts";
import { system } from "./lib/system.ts";

// Two tests wait for the end of a token of 5 minutes, so all tests run at the same time.
test.describe.configure({ mode: "parallel" });

const nextHop = "next-hop-1.f2.test:1025";
/** RFC 3339 with "Z". */
const time = expect.stringMatching(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z$/u);
const text = expect.stringMatching(/\S/u);

function newDomain(): string {
  return `l-${randomUUID().slice(0, 13)}.example`;
}

async function expectLoginPage(page: Page): Promise<void> {
  await expect(page).toHaveURL((url) => url.host === system.adminHost && url.pathname === "/login");
  await expect(page.getByRole("button", { name: "Log in" })).toBeVisible();
}

/** The page "Role missing" (FR-005). It has no data and no form. */
async function expectRoleMissing(page: Page): Promise<void> {
  await expect(page.getByText(/role (?:is )?missing/iu).first()).toBeVisible();
  await expect(logOutButton(page)).toBeVisible();
  await expect(page.getByRole("table")).toHaveCount(0);
  await expect(page.getByRole("textbox")).toHaveCount(0);
}

test("the login goes only through the identity provider, and starts a session (FR-002, FR-009)", async ({ page }) => {
  const account = await createAccount({ administrator: true });
  await openPage(page, `${adminUi}/domains`);
  await expectLoginPage(page);
  // No local account: the page has one button and no field.
  await expect(page.getByRole("button")).toHaveCount(1);
  await expect(page.locator("input:not([type=hidden])")).toHaveCount(0);
  await startLogin(page);
  await expect(page).toHaveURL((url) => url.host === system.loginHost);
  await logIn(page, account);
  // Contract of the admin UI: each page with a session shows "Log out".
  await expect(logOutButton(page)).toBeVisible();

  const id = await accountId(account);
  const line = await waitForLine("admin-ui", (entry) => {
    const all = JSON.stringify(entry);
    return isEvent(entry, "login") && (all.includes(id) || all.includes(account.name));
  });
  // FR-009 and contract of the admin UI, table "Log".
  expect(line).toMatchObject({ time, result: "success", account: text, sourceAddress: system.runnerAddress });
});

test("a login with a wrong answer of the provider fails and is in the log (FR-009)", async ({ request }) => {
  const trace = newTrace();
  const code = randomUUID();
  const failed = await request.get(`${adminUi}/login/callback?code=${code}&state=${randomUUID()}`, { headers: trace.headers });
  expect(new URL(failed.url()).pathname).toBe("/login");
  const after = await request.get(`${adminUi}/domains`);
  expect(new URL(after.url()).pathname).toBe("/login");
  const line = await waitForLine("admin-ui", (entry) => isEvent(entry, "login") && entry["traceId"] === trace.id);
  expect(line).toMatchObject({ time, result: "failure", reason: text, sourceAddress: system.runnerAddress });
  expect(JSON.stringify(await logLines("admin-ui"))).not.toContain(code);
});

test("the provider logs each login, without the password (FR-009)", async ({ page }) => {
  const account = await createAccount({ administrator: true });
  const id = await accountId(account);
  await openPage(page, authorizationUrl("http://127.0.0.1:1/callback"));
  const wrong = randomUUID();
  await fillPassword(page, account, wrong);
  await expect(page.getByLabel("Password", { exact: true })).toBeVisible();
  void await apiToken(page, account);
  for (const event of ["LOGIN_ERROR", "LOGIN"]) {
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    const line = await waitForLine("keycloak", (entry) => {
      const all = JSON.stringify(entry);
      return all.includes(id) && new RegExp(`\\b${event}\\b`, "u").test(all);
    });
    expect(JSON.stringify(line)).toContain(system.runnerAddress);
  }
  const log = JSON.stringify(await logLines("keycloak"));
  expect(log).not.toContain(wrong);
  expect(log).not.toContain(account.password);
});

test("the temporary account cannot use the admin UI (1.8, FR-004, Q-124)", async ({ page }) => {
  const account = await temporaryAccount();
  // 256 random bits need 40 printable characters or more. So it is no default password.
  expect(account.password.length).toBeGreaterThanOrEqual(40);
  await startLogin(page);
  await fillPassword(page, account);
  // Still the page of the provider, which asks for the password again.
  await expect(page).toHaveURL((url) => url.host === system.loginHost);
  await expect(page.getByLabel("Password", { exact: true })).toBeVisible();
  await openPage(page, `${adminUi}/domains`);
  await expectLoginPage(page);
});

test("a named account replaces the temporary one and sets up its second factor (1.9, FR-055, Q-124)", async ({ page }) => {
  // A second account of the same kind: without the real one, no later test could create an account.
  const temporary = await createSecondTemporaryAccount();
  const named = await createAccount({ administrator: true, as: temporary });
  await removeAccount(temporary, { realm: "master", as: temporary });
  expect((await logInToProvider(temporary)).ok).toBe(false);

  await startLogin(page);
  await fillPassword(page, named);
  // The first login shows the page that sets up the one-time code.
  await expect(page.locator("#totpSecret")).toBeAttached();
  await fillCode(page, named);
  await expect(page).toHaveURL(`${adminUi}/domains`);
  const add = { name: "Add domain" };
  await expect(page.getByRole("button", add).or(page.getByRole("link", add))).toBeVisible();
});

test("each login needs the second factor (FR-055)", async ({ page, browser }) => {
  const account = await createAccount({ administrator: true });
  void await apiToken(page, account);
  const context = await browser.newContext();
  const second = await context.newPage();
  void await authorize(second, account, async () => {
    await fillPassword(second, account);
    const code = second.getByLabel("One-time code");
    await expect(code).toBeVisible();
    const right = await nextCode(account);
    await code.fill(String((Number(right) + 1) % 1_000_000).padStart(6, "0"));
    await second.getByRole("button", { name: "Sign In" }).click();
    // A wrong code is refused: the provider asks again.
    await expect(second).toHaveURL((url) => url.host === system.loginHost);
    await expect(code).toHaveValue("");
    await code.fill(right);
    await second.getByRole("button", { name: "Sign In" }).click();
  });
  await context.close();
});

test("wrong passwords block an account for a limited time (FR-054)", async ({ page }) => {
  test.setTimeout(150_000);
  const account = await createAccount({ administrator: true });
  await openPage(page, authorizationUrl("http://127.0.0.1:1/callback"));
  const answers: string[] = [];
  // Five wrong ones, then the right one.
  for (const password of [...Array.from({ length: 5 }, () => randomUUID()), account.password]) {
    // oxlint-disable no-await-in-loop -- one try after the other, as a person does.
    const answer = page.waitForResponse((response) => response.request().method() === "POST");
    await fillPassword(page, account, password);
    await answer;
    await expect(page.getByLabel("Password", { exact: true })).toHaveValue("");
    void answers.push(await page.locator("body").innerText());
    // oxlint-enable no-await-in-loop
  }
  // Refused, with the same message as a wrong password.
  expect(answers.at(-1)).toBe(answers[0]);
  // The first block lasts 1 minute.
  await page.waitForTimeout(65_000);
  await fillPassword(page, account);
  await expect(page.getByLabel("One-time code")).toBeVisible();
});

test("the provider refuses a common password for an account (OWASP ASVS 5.0.0, 6.2.4 and 6.2.12)", async () => {
  const account = await createAccount({ administrator: false });
  const path = `/users/${await accountId(account)}/reset-password`;
  // Each one is long enough, so only the list can refuse it. Upper case changes nothing.
  for (const value of ["password1", "PassWord1", "1234567890"]) {
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    await expect(provider(path, "PUT", { type: "password", value, temporary: false }), value).rejects.toThrow("400 {\"error\":\"invalidPasswordBlacklistedMessage\"");
  }
  // The control: the same call takes another password.
  expect((await provider(path, "PUT", { type: "password", value: randomUUID(), temporary: false })).status).toBe(204);
});

test("an account without the role gets no page and no data (FR-005, FR-057)", async ({ page, browser }) => {
  const account = await createAccount({ administrator: false });
  const context = await browser.newContext();
  const api = new SettingsApi(await apiToken(await context.newPage(), account));
  await context.close();
  const trace = newTrace();
  void await expectProblem(await api.call("GET", "/domains", { headers: trace.headers }), 403, "role-missing");
  const domain = newDomain();
  const values = { headers: { "if-none-match": "*" }, body: { nextHop, spamLevel: 5 } };
  void await expectProblem(await api.call("PUT", `/domains/${domain}`, values), 403, "role-missing");
  void await expectProblem(await api.call("GET", "/users/me"), 403, "role-missing");
  const line = await waitForLine("config-read", (entry) => entry["traceId"] === trace.id && isEvent(entry, "requestRejected"));
  expect(line).toMatchObject({ time, account: text, reason: text, sourceAddress: system.runnerAddress });

  await startLogin(page);
  await fillPassword(page, account);
  await fillCode(page, account);
  await expectRoleMissing(page);
  for (const path of ["/domains", "/domains/new", `/domains/${domain}`]) {
    // oxlint-disable-next-line no-await-in-loop -- one page.
    await openPage(page, `${adminUi}${path}`, 403);
    // oxlint-disable-next-line no-await-in-loop -- as above.
    await expectRoleMissing(page);
  }
});

test("the API rejects each request without a valid token (FR-006, FR-057)", async () => {
  const requests = [
    { method: "GET", path: "/users/me", part: "config-read" },
    { method: "GET", path: "/domains", part: "config-read" },
    { method: "GET", path: "/domains/a.example", part: "config-read" },
    { method: "GET", path: "/changes?domain=a.example", part: "config-read" },
    { method: "GET", path: "/changes/1", part: "config-read" },
    { method: "PUT", path: `/domains/${newDomain()}`, part: "config-write" },
  ] as const;
  void await Promise.all(
    requests.map(async ({ method, path, part }) => {
      const trace = newTrace();
      const body = method === "PUT" ? { body: JSON.stringify({ nextHop, spamLevel: 5 }) } : {};
      const headers = { ...trace.headers, "content-type": "application/json", "if-none-match": "*" };
      const answer = await fetch(`https://${system.apiHost}${path}`, { method, headers, ...body });
      void await expectProblem(answer, 401, "unauthenticated");
      expect(answer.headers.get("www-authenticate")).toMatch(/^Bearer\b/u);
      const line = await waitForLine(part, (entry) => entry["traceId"] === trace.id && isEvent(entry, "requestRejected"));
      expect(line).toMatchObject({ time, reason: text, sourceAddress: system.runnerAddress });
    }),
  );
});

test("the admin UI shows no data without a login (FR-006, FR-057)", async ({ request }) => {
  const api = await administratorApi();
  const domain = newDomain();
  const { revision } = await api.apply(domain, { nextHop, spamLevel: 5 });
  const change = `/domains/${domain}/changes/${revision}`;
  for (const path of ["/", "/domains", "/domains/new", `/domains/${domain}`, change]) {
    const trace = newTrace();
    // oxlint-disable-next-line no-await-in-loop -- one after the other gives one clear message.
    const answer = await request.get(`${adminUi}${path}`, { headers: trace.headers });
    expect(new URL(answer.url()).pathname, path).toBe("/login");
    // oxlint-disable-next-line no-await-in-loop -- as above.
    expect(await answer.text()).not.toContain(nextHop);
  }
  const trace = newTrace();
  const result = await request.get(`${adminUi}${change}/result`, { headers: trace.headers });
  expect(await result.text()).not.toMatch(/\bapplied\b/u);
  const line = await waitForLine("admin-ui", (entry) => entry["traceId"] === trace.id && isEvent(entry, "requestRejected"));
  expect(line).toMatchObject({ time, reason: text, sourceAddress: system.runnerAddress });
});

interface CaughtForm {
  readonly url: string;
  readonly data: string;
  readonly type: string;
}

/** Stops the form on its way, so that a test can send it with other headers. */
async function catchForm(page: Page): Promise<CaughtForm> {
  const caught = Promise.withResolvers<CaughtForm>();
  void await page.route(`${adminUi}/domains/new`, async (route) => {
    const request = route.request();
    if (request.method() !== "POST") {
      await route.continue();
      return;
    }
    caught.resolve({
      url: request.url(),
      data: request.postData() ?? "",
      type: request.headers()["content-type"] ?? "",
    });
    await route.abort();
  });
  await save(page);
  return await caught.promise;
}

test("a change from another origin is rejected, and nothing is stored (FR-007, FR-057, Q-06)", async ({ page }) => {
  const api = await administratorApi();
  const domain = newDomain();
  void await logInNewAdministrator(page);
  await openNewDomain(page, domain, nextHop);
  const { url, data, type } = await catchForm(page);
  const send = async (headers: Record<string, string>): Promise<APIResponse> =>
    // The request has the cookie of the session.
    await page.request.post(url, {
      data,
      headers: { "content-type": type, ...headers },
      maxRedirects: 0,
    });
  const wrong: Record<string, string>[] = [
    { origin: "https://outside.example", "sec-fetch-site": "cross-site" },
    { origin: `https://${system.loginHost}`, "sec-fetch-site": "same-site" },
    { origin: "https://outside.example" },
    // Contract of the admin UI: neither header is no proof either.
    {},
  ];
  for (const headers of wrong) {
    const trace = newTrace();
    // oxlint-disable no-await-in-loop -- one after the other gives one clear message.
    const answer = await send({ ...headers, ...trace.headers });
    expect(answer.status(), JSON.stringify(headers)).toBe(403);
    const line = await waitForLine("admin-ui", (entry) => entry["traceId"] === trace.id && isEvent(entry, "requestRejected"));
    expect(line).toMatchObject({ time, reason: text, sourceAddress: system.runnerAddress });
    // oxlint-enable no-await-in-loop
  }
  expect(await api.changes(domain)).toEqual([]);
  // The same form from the admin UI is accepted: `303` after a save.
  expect((await send({ origin: adminUi, "sec-fetch-site": "same-origin" })).status()).toBe(303);
  expect(await api.changes(domain)).toHaveLength(1);
});

test("a change after the end of the session is rejected, and the page asks for a login (FR-006)", async ({ page }) => {
  const api = await administratorApi();
  const domain = newDomain();
  void await logInNewAdministrator(page);
  await openNewDomain(page, domain, nextHop);
  const other = await page.context().newPage();
  await openPage(other, `${adminUi}/domains`);
  await logOutButton(other).click();
  await expect(logOutButton(other)).toBeHidden();
  await save(page);
  await expectLoginPage(page);
  expect(await api.changes(domain)).toEqual([]);
});

test("a logout ends the session here and at the provider (FR-008)", async ({ page }) => {
  const account = await logInNewAdministrator(page);
  const cookies = await page.context().cookies(adminUi);
  const cookie = cookies.map(({ name, value }) => `${name}=${value}`).join("; ");
  const withOldCookie = async (): Promise<Response> => await fetch(`${adminUi}/domains`, { headers: { cookie }, redirect: "manual" });
  expect((await withOldCookie()).status).toBe(200);
  await logOutButton(page).click();
  await expect(logOutButton(page)).toBeHidden();

  // A copy of the old cookie does not work any more.
  const answer = await withOldCookie();
  expect(new URL(answer.headers.get("location") ?? "about:blank", adminUi).pathname).toBe("/login");
  // The provider asks for the password again.
  await startLogin(page);
  await expect(page.getByLabel("Password", { exact: true })).toBeVisible();

  const id = await accountId(account);
  const line = await waitForLine("admin-ui", (entry) => {
    const all = JSON.stringify(entry);
    return isEvent(entry, "logout") && (all.includes(id) || all.includes(account.name));
  });
  expect(line).toMatchObject({ time, account: text });
});

/** FR-053: the access ends within 5 minutes. */
const accessLimit = 300_000;

/** Removes the access and waits for the end of the limit. After that, no request may work. */
async function afterLimit(remove: () => Promise<void>): Promise<void> {
  await remove();
  await sleep(accessLimit);
}

test("without the role, the access to the API ends within 5 minutes (FR-053)", async ({ page }) => {
  test.setTimeout(accessLimit + 60_000);
  const account = await createAccount({ administrator: true });
  const api = new SettingsApi(await apiToken(page, account));
  expect((await api.call("GET", "/users/me")).status).toBe(200);
  await afterLimit(async () => {
    await removeRole(account);
  });
  expect((await api.call("GET", "/users/me")).status).toBe(401);
});

test("without the role, the access to the admin UI ends within 5 minutes (FR-053)", async ({ page }) => {
  test.setTimeout(accessLimit + 60_000);
  const account = await logInNewAdministrator(page);
  await afterLimit(async () => {
    await removeRole(account);
  });
  await openPage(page, `${adminUi}/domains`, 403);
  await expectRoleMissing(page);
});

test("without the account, the access to the admin UI ends within 5 minutes (FR-053)", async ({ page }) => {
  test.setTimeout(accessLimit + 60_000);
  const account = await logInNewAdministrator(page);
  await afterLimit(async () => {
    await removeAccount(account);
  });
  await openPage(page, `${adminUi}/domains`);
  await expectLoginPage(page);
});

for (const host of [system.adminHost, system.apiHost, system.loginHost]) {
  test(`${host} sets HSTS (FR-019)`, async () => {
    const path = host === system.loginHost ? "/realms/f2/.well-known/openid-configuration" : "/";
    const answer = await fetch(`https://${host}${path}`, { redirect: "manual" });
    // Contract of the admin UI, table "Protection". All admin hosts have the same rule.
    expect(answer.headers.get("strict-transport-security")).toBe("max-age=31536000; includeSubDomains");
  });
}

test("settings-api-client: a login without PKCE is refused (FR-055)", async ({ page }) => {
  const redirect = "http://127.0.0.1:8400/callback";
  const changes = { code_challenge: "", code_challenge_method: "" };
  const answer = await fetch(authorizationUrl(redirect, changes), { redirect: "manual" });
  const location = new URL(answer.headers.get("location") ?? "about:blank");
  expect(location.searchParams.get("error")).toBe("invalid_request");
  expect(location.searchParams.has("code")).toBe(false);
  // The control: with PKCE, the provider asks for the password.
  await openPage(page, authorizationUrl(redirect));
  await expect(page.getByLabel("Password", { exact: true })).toBeVisible();
});

test("settings-api-client: a wrong verifier gets no token (FR-055)", async ({ page }) => {
  const grant = await authorize(page, await createAccount({ administrator: true }));
  const answer = await exchange({ ...grant, verifier: randomBytes(32).toString("base64url") });
  expect(answer.status).toBe(400);
  // RFC 6749, section 5.2.
  expect(await answer.json()).toMatchObject({ error: "invalid_grant" });
});

test("settings-api-client: another address for the answer is refused (FR-055)", async ({ page }) => {
  const wrong = ["http://127.0.0.1:8400/other", "http://192.0.2.1:8400/callback", "https://outside.example/callback"];
  for (const address of wrong) {
    // oxlint-disable no-await-in-loop -- one page.
    const answer = await page.goto(authorizationUrl(address));
    expect(answer?.status(), address).toBe(400);
    expect(new URL(page.url()).host).toBe(system.loginHost);
    await expect(page.getByLabel("Password", { exact: true })).toHaveCount(0);
    // oxlint-enable no-await-in-loop
  }
});

/** Sends the right password to the provider without a browser. */
async function passwordLogin(client: string, account: Account): Promise<Response> {
  const body = new URLSearchParams({
    grant_type: "password",
    client_id: client,
    scope: "openid",
    username: account.name,
    password: account.password,
  });
  return await fetch(`${endpoint}/token`, { method: "POST", body });
}

test("no client gives a token for a password or a device without a browser (FR-055)", async () => {
  const account = await createAccount({ administrator: true });
  for (const client of ["settings-api-client", "admin-cli"]) {
    // oxlint-disable no-await-in-loop -- one after the other gives one clear message.
    const password = await passwordLogin(client, account);
    expect(password.ok, client).toBe(false);
    expect(await password.json()).not.toHaveProperty("access_token");
    const device = await fetch(`${endpoint}/auth/device`, { method: "POST", body: new URLSearchParams({ client_id: client }) });
    expect(device.ok, client).toBe(false);
    expect(await device.json()).not.toHaveProperty("device_code");
    // oxlint-enable no-await-in-loop
  }
});

test("settings-api-client: the token is valid for 5 minutes and cannot be renewed (FR-053)", async ({ page }) => {
  const answer = await exchange(await authorize(page, await createAccount({ administrator: true })));
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- RFC 6749, section 5.1.
  const tokens = (await answer.json()) as { access_token: string };
  // The token has the exact times. "expires_in" is 299 if the clock moves on before the answer.
  const claims = Buffer.from(tokens.access_token.split(".")[1] ?? "", "base64url").toString("utf8");
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- RFC 7519, section 4.1.
  const { exp, iat } = JSON.parse(claims) as { exp: number; iat: number };
  expect(exp - iat, "seconds").toBe(300);
  expect(tokens).not.toHaveProperty("refresh_token");
});
