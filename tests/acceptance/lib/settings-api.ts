import { createAccount } from "./accounts.ts";
import { apiToken } from "./login.ts";
import { chromium } from "@playwright/test";
import { setTimeout as sleep } from "node:timers/promises";
import { system } from "./system.ts";

export interface DomainSettings {
  readonly nextHop: string;
  readonly spamLevel: 1 | 5 | 10;
}

export interface Change {
  readonly revision: number;
  readonly domain: string;
  readonly result: "waiting" | "applied" | "failed";
  readonly reason?: string;
}

/** Calls the settings API as a script of an administrator does. */
export class SettingsApi {
  readonly #token: string;

  constructor(token: string) {
    this.#token = token;
  }

  async call(method: string, path: string, options: { headers?: Record<string, string>; body?: unknown } = {}): Promise<Response> {
    return await fetch(`https://${system.apiHost}${path}`, {
      method,
      headers: { authorization: `Bearer ${this.#token}`, "content-type": "application/json", ...options.headers },
      ...(options.body === undefined ? {} : { body: JSON.stringify(options.body) }),
    });
  }

  /** Adds or changes a domain, and waits until each mail server uses the change. */
  async apply(domain: string, settings: DomainSettings): Promise<Change> {
    const found = await this.call("GET", `/domains/${domain}`);
    const headers: Record<string, string> =
      found.status === 404 ? { "if-none-match": "*" } : { "if-match": found.headers.get("etag") ?? "" };
    const stored = await this.call("PUT", `/domains/${domain}`, { headers, body: settings });
    if (stored.status !== 202) {
      throw new Error(`PUT ${domain}: ${stored.status} ${await stored.text()}`);
    }
    const change = await this.result(stored.headers.get("location") ?? "");
    if (change.result !== "applied") {
      throw new Error(`${domain}: ${change.result} ${change.reason ?? ""}`);
    }
    return change;
  }

  /** Waits for the result of a change, at most 10 seconds. */
  async result(location: string): Promise<Change> {
    const end = Date.now() + 10_000;
    for (;;) {
      // oxlint-disable-next-line no-await-in-loop -- each question comes after the answer before it.
      const answer = await this.call("GET", location);
      // oxlint-disable-next-line typescript/no-unsafe-type-assertion, no-await-in-loop -- settings-api.openapi.yaml.
      const change = (await answer.json()) as Change;
      if (change.result !== "waiting" || Date.now() > end) {
        return change;
      }
      // oxlint-disable-next-line no-await-in-loop -- as above.
      await sleep(100);
    }
  }
}

/** Logs a new administrator in through the browser. */
export async function administratorApi(): Promise<SettingsApi> {
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    return new SettingsApi(await apiToken(page, await createAccount({ administrator: true })));
  } finally {
    await browser.close();
  }
}
