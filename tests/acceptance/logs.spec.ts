// oxlint-disable import/max-dependencies -- a story test uses most of the test library.
import { randomUUID } from "node:crypto";
import { expect, test, type Page } from "@playwright/test";
import { accountId, createAccount, logInToProvider } from "./lib/accounts.ts";
import { adminUi, logIn } from "./lib/admin-ui.ts";
import {
  causeWrongHandshake,
  containersWithoutLog,
  findPatterns,
  findValues,
  hasEvent,
  linesOf,
  nodeLog,
  readAllLogs,
  removeCopy,
  timeOf,
  type AllLogs,
} from "./lib/all-logs.ts";
import { newTrace, textLines } from "./lib/logs.ts";
import { receivedMails, reloadMailServer, sendMail, sendMails } from "./lib/mail.ts";
import { testMessage } from "./lib/messages.ts";
import { installedSecrets, usedSecrets } from "./lib/secrets.ts";
import { administratorApi } from "./lib/settings-api.ts";
import { kubectl } from "./lib/system.ts";

const settings = { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 } as const;

/** Reads the logs until the check passes. The proxies write their lines up to 10 seconds later. */
async function untilLogs(check: (logs: AllLogs) => void | Promise<void>): Promise<void> {
  await expect(async () => {
    const logs = await readAllLogs();
    try {
      await check(logs);
    } finally {
      await removeCopy(logs);
    }
  }).toPass({ intervals: [2000], timeout: 60_000 });
}

test.beforeEach(() => {
  test.setTimeout(180_000);
});

/** Each part does one thing with a value that only its log line has. */
async function useEachPart(page: Page): Promise<Readonly<Record<string, (logs: AllLogs) => boolean>>> {
  const account = await createAccount({ administrator: true });
  await logIn(page, account);
  const user = await accountId(account);
  const api = await administratorApi();
  const domain = `o-${randomUUID().slice(0, 13)}.example`;
  const [write, read] = [newTrace(), newTrace()];
  const saved = Date.now();
  const stored = await api.call("PUT", `/domains/${domain}`, { headers: { ...write.headers, "if-none-match": "*" }, body: settings });
  const change = await api.result(stored.headers.get("location") ?? "", saved);
  expect(change.result).toBe("applied");
  expect((await api.call("GET", `/domains/${domain}`, { headers: read.headers })).status).toBe(200);
  const sender = `${randomUUID()}@outside.example`;
  const message = await testMessage("clean", `user@${domain}`);
  const start = new Date().toISOString();
  expect((await sendMail({ from: sender, recipients: [`user@${domain}`], message: message.text })).data).toMatch(/^250 /u);
  const revision = String(change.revision);
  return {
    "admin-ui": (logs) => hasEvent(linesOf(logs, "admin-ui"), "login", user),
    "config-read": (logs) => hasEvent(linesOf(logs, "config-read"), "GET /domains/{domain}", read.id),
    "config-write": (logs) => hasEvent(linesOf(logs, "config-write"), "changeStored", write.id),
    "config-worker": (logs) => hasEvent(linesOf(logs, "config-worker"), "changeApplied", revision),
    "smtp-access": (logs) => hasEvent(linesOf(logs, "smtp-access"), "recipient answered", `"sender":"${sender}","recipient":"user@${domain}"`),
    keycloak: (logs) => linesOf(logs, "keycloak").some((line) => /\bLOGIN\b/u.test(line) && line.includes(user)),
    "mta-in": (logs) => linesOf(logs, "mta-in").some((line) => line.includes(`from=<${sender}>`)),
    "content-filter": (logs) => linesOf(logs, "content-filter").some((line) => line.includes(`id: <${message.id}@`)),
    postgresql: (logs) => linesOf(logs, "postgresql").some((line) => line.includes('identity="CN=config-write"')),
    "proxy for admin": (logs) => linesOf(logs, "envoy", "envoy-f2-admin").some((line) => line.includes(write.id)),
    "proxy for mail": (logs) =>
      linesOf(logs, "envoy", "envoy-f2-mail").some((line) => timeOf(line) >= start),
  };
}

test("each part has its log lines (SC-010)", async ({ page }) => {
  const known = await useEachPart(page);
  await untilLogs(async (logs) => {
    const missing = Object.entries(known).filter(([, isThere]) => !isThere(logs)).map(([part]) => part);
    expect(missing, "parts without their known line").toEqual([]);
    expect(await containersWithoutLog(logs), "containers without a log file").toEqual([]);
  });
});

test("each error of the database names the user and the client", async () => {
  const mark = `refused_${randomUUID().replaceAll("-", "_")}`;
  const ask = async (options: readonly string[]): Promise<string> =>
    await kubectl(["exec", "postgresql-0", "--container", "postgresql", "--", "psql", ...options, "--command", mark]);
  // On its own socket, the database refuses the text. Through the network, it refuses the login to an unknown database.
  await expect(ask(["--username", "postgres"])).rejects.toThrow(mark);
  await expect(ask([`host=127.0.0.1 user=config-read dbname=${mark} sslmode=require`])).rejects.toThrow("FATAL");
  await untilLogs((logs) => {
    const lines = linesOf(logs, "postgresql").filter((line) => /(?:ERROR|FATAL): /u.test(line) && line.includes(mark));
    const starts = lines.map((line) => /^\[\d+\] (?<start>.*?) (?:ERROR|FATAL): /u.exec(line)?.groups?.["start"]);
    expect(starts).toEqual(["user=postgres client=[local]", expect.stringMatching(/^user=config-read client=127\.0\.0\.1\(\d+\)$/u)]);
  });
});

/**
 * Two programs of Postfix write statistics with a time: `anvil` counts clients, and `scache` keeps open connections to a next hop.
 * They write them each 10 minutes and at their end. A reload ends them. Postfix keeps a connection only if more mail waits.
 */
async function writeStatistics(): Promise<void> {
  const api = await administratorApi();
  const domain = `o-${randomUUID().slice(0, 13)}.example`;
  void await api.apply(domain, settings);
  const messages = await Promise.all(Array.from({ length: 40 }, async () => await testMessage("clean", `user@${domain}`)));
  const results = await sendMails(messages.map(({ text }) => ({ from: "sender@outside.example", recipients: [`user@${domain}`], message: text })));
  for (const { data } of results) { expect(data).toMatch(/^250 /u); }
  await expect.poll(async () => (await receivedMails("next-hop-1", domain)).length, { timeout: 60_000 }).toBe(messages.length);
  await reloadMailServer();
  await expect.poll(async () => {
    const lines = await textLines("mta-in");
    const last = lines.slice(lines.findLastIndex((line) => / postfix\/master\[\d+\]: reload /u.test(line)));
    return ["anvil", "scache"].filter((program) => last.some((line) => line.includes(` postfix/${program}[`) && line.includes(": statistics: ")));
  }, { message: "programs with statistics after the reload" }).toEqual(["anvil", "scache"]);
}

test("no log line has its time in another format than RFC 3339 (FR-009)", async ({ page }) => {
  /** RFC 3339 with `T` and `Z`. Kubernetes writes such a time before each line. */
  const correctTime = /\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z/gu;
  /** The time of Postfix, e.g. `Dec 28 12:57:57`. */
  const postfixTime = /[A-Z][a-z]{2} [ \d]\d \d{2}:\d{2}:\d{2}/u;
  void await useEachPart(page);
  await writeStatistics();
  await causeWrongHandshake();
  const logs = await readAllLogs();
  try {
    const programs = [
      ...logs.files.map(({ pod, container, lines }) => ({ name: `${pod} ${container}`, lines })),
      { name: "Kubernetes", lines: await nodeLog() },
    ];
    for (const { name, lines } of programs) {
      const wrong = lines.filter((line) => {
        const rest = line.replaceAll(correctTime, (time) => " ".repeat(time.length));
        // The text of a message can have a time too, e.g. of a mail. It comes later in the line.
        // Postfix writes no text of a message in its own format of a time. So its lines have none at any place.
        return /\d{1,2}:\d{2}:\d{2}/u.test(rest.slice(0, 40)) || (line.includes(" postfix/") && postfixTime.test(line));
      });
      expect.soft(wrong.slice(0, 3), `lines of ${name} with a time of another format`).toEqual([]);
    }
  } finally {
    await removeCopy(logs);
  }
});

test("a line break in a domain, a path or a sender address starts no new log entry (FR-009, SC-010)", async ({ request }) => {
  /** Kubernetes ends a log entry at LF. A terminal also goes back to the start of the line at CR. */
  const lineBreaks = ["\n", "\r", "\r\n"];
  const mark = `forged-${randomUUID()}`;
  const api = await administratorApi();
  const trace = newTrace();
  const domain = `o-${randomUUID().slice(0, 13)}.example`;
  void await api.apply(domain, settings);
  for (const lineBreak of lineBreaks) {
    const wrong = `a.example${lineBreak}${mark}`;
    const path = `/domains/${encodeURIComponent(wrong)}`;
    const headers = { ...trace.headers, "if-none-match": "*" };
    // oxlint-disable no-await-in-loop -- one after the other gives one clear message.
    expect((await api.call("PUT", path, { headers, body: settings })).status, "a domain").toBe(422);
    expect((await api.call("PUT", `/domains/${domain}`, { headers, body: { ...settings, nextHop: wrong } })).status, "a next hop").toBe(422);
    // The answers to such values can be different. Only the log counts, and the checks below read it.
    void await request.get(`${adminUi}${path}`, { headers: trace.headers });
    void await request.get(`${adminUi}/${encodeURIComponent(wrong)}`, { headers: trace.headers });
    // The provider logs a failed login.
    expect((await logInToProvider({ name: wrong, password: randomUUID() })).ok).toBe(false);
    const message = await testMessage("clean", `user@${domain}`);
    const text = message.text.replace(/^Message-ID: </mu, () => `Message-ID: <${wrong}`);
    void await sendMail({ from: `"a${lineBreak}${mark}"@outside.example`, recipients: [`user@${domain}`], message: text });
    void await sendMail({ from: "sender@outside.example", recipients: [`user@${wrong}`, `user@${domain}`], message: text });
    // oxlint-enable no-await-in-loop
  }
  await untilLogs((logs) => {
    // The proof that the values reached the parts.
    for (const part of ["mta-in", "content-filter"]) {
      expect(linesOf(logs, part).filter((line) => line.includes(mark)).length, `lines of ${part}`).toBeGreaterThan(0);
    }
    for (const part of ["admin-ui", "config-write"]) {
      expect(linesOf(logs, part).filter((line) => line.includes(trace.id)).length, `lines of ${part}`).toBeGreaterThan(0);
    }
    const forged = logs.files.flatMap((file) =>
      file.lines
        .flatMap((line) => line.split("\r"))
        .filter((line) => line.trimStart().startsWith(mark))
        .map((line) => `${file.pod} ${file.container}: ${line}`),
    );
    expect(forged, "lines that a client made").toEqual([]);
  });
});

/** A one-time code has only 6 digits. So the search covers only the lines of this login, in the parts that see the code. */
async function logInWithCode(page: Page): Promise<{ readonly code: RegExp; readonly start: string }> {
  const start = new Date().toISOString();
  const account = await createAccount({ administrator: true });
  await logIn(page, account);
  expect(account.lastCode).toMatch(/^\d{6}$/u);
  return { code: new RegExp(String.raw`(?<![\d.])${account.lastCode ?? ""}(?!\d)`, "u"), start };
}

test("no password, token, cookie or login code is in any log (FR-009, SC-010)", async ({ page }) => {
  /** Secrets of any person, also of those that no test knows. */
  const secretPatterns = [
    // A JSON Web Token.
    String.raw`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`,
    String.raw`Bearer [A-Za-z0-9._~+/-]{16,}`,
    String.raw`__Host-(session|login)=.`,
    String.raw`[?&](code|state|access_token|refresh_token|id_token_hint|code_verifier|client_secret)=[^&[:space:]"]{6,}`,
    String.raw`PRIVATE KEY-----`,
  ];
  const trace = newTrace();
  const { code, start } = await logInWithCode(page);
  // Only the log counts: the check below finds this request there.
  void await page.request.get(`${adminUi}/login/callback?code=${randomUUID()}&state=${randomUUID()}`, { headers: trace.headers });
  await untilLogs((logs) => {
    expect(linesOf(logs, "envoy", "envoy-f2-admin").some((line) => line.includes(trace.id))).toBe(true);
  });
  const logs = await readAllLogs();
  try {
    // The control: the search finds a value that is in the logs.
    expect(await findValues(logs, [trace.id])).not.toEqual([]);
    const secrets = [...(await usedSecrets()), ...(await installedSecrets())];
    expect(await findValues(logs, secrets), "lines with a secret").toEqual([]);
    expect(await findPatterns(logs, secretPatterns), "lines that look like a secret").toEqual([]);
    const own = [...linesOf(logs, "admin-ui"), ...linesOf(logs, "keycloak")].filter((line) => timeOf(line) >= start);
    expect(own.length, "lines of this login").toBeGreaterThan(0);
    expect(own.filter((line) => code.test(line)).length, "lines with the one-time code").toBe(0);
  } finally {
    await removeCopy(logs);
  }
});
