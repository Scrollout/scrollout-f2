import { readFileSync } from "node:fs";
import type { Browser, Page, Route } from "@playwright/test";

/** An answer to one question of a script. */
export interface Answer {
  readonly status: number;
  readonly body: string;
  /** The default is the type of a page. */
  readonly contentType?: string;
}

/** The question ends without an answer, as in a fault of the network. */
export const noConnection = "no connection";

/** An answer that comes only when the test gives it. */
export class LateAnswer {
  readonly #asked = Promise.withResolvers<void>();
  readonly #given = Promise.withResolvers<Answer>();

  /** Ends as soon as the script has sent its question. */
  get asked(): Promise<void> {
    return this.#asked.promise;
  }

  async take(): Promise<Answer> {
    this.#asked.resolve();
    return await this.#given.promise;
  }

  give(answer: Answer): void {
    this.#given.resolve(answer);
  }
}

export type Reply = Answer | LateAnswer | typeof noConnection;

export interface Content {
  /** The name of a script in admin-ui/static/. */
  readonly script: string;
  readonly html: string;
  /** The script sees this number of milliseconds since its start. */
  readonly age?: number;
}

/** Each random wait is as long as its limit. The page notes each wait, and goes on at once. */
function replaceTime(age: number): void {
  const start = Date.now();
  let isFirst = true;
  Date.now = () => {
    const now = isFirst ? start : start + age;
    isFirst = false;
    return now;
  };
  Math.random = () => 1;
  const setRealTimeout = globalThis.setTimeout;
  const waits: number[] = [];
  void Object.assign(globalThis, {
    waits,
    setTimeout: (run: () => void, wait: number) => {
      void waits.push(wait);
      return setRealTimeout(run, 0);
    },
  });
}

/** Without a reply, the question stays open. */
async function fulfil(route: Route, reply: Reply | undefined): Promise<void> {
  if (reply === noConnection) {
    await route.abort();
  } else if (reply !== undefined) {
    await route.fulfill({ contentType: "text/html", ...(reply instanceof LateAnswer ? await reply.take() : reply) });
  }
}

/** The dialogs of session.js, as in admin-ui/templates/session.html. */
export const dialogs = `
  <dialog id="session-warning"><p role="alert" hidden>The session was not extended</p><button>Stay logged in</button></dialog>
  <dialog id="session-last-warning"></dialog>
  <dialog id="session-ended"></dialog>`;

/** An answer to session.js. */
export function timeLeft(secondsLeft: number): Answer {
  return { status: 200, body: JSON.stringify({ secondsLeft, canExtend: true }) };
}

/** Opens a page with a script of the admin UI. It gets these replies, one after the other. After the last one, no answer comes. */
export async function openScript(browser: Browser, { script, html, age = 0 }: Content, replies: readonly Reply[]): Promise<Page> {
  const address = "https://admin.example/domains/a.example/changes/1";
  const page = await browser.newPage();
  const left = [...replies];
  void await page.addInitScript(replaceTime, age);
  void await page.route("**/*", async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname.startsWith("/static/")) {
      const text = readFileSync(new URL(`../../../admin-ui${pathname}`, import.meta.url), "utf8");
      await route.fulfill({ contentType: "text/javascript", body: text });
    } else if (route.request().url() === address) {
      await route.fulfill({ contentType: "text/html", body: `${html}<script type="module" src="/static/${script}"></script>` });
    } else {
      await fulfil(route, left.shift());
    }
  });
  void await page.goto(address);
  return page;
}

/** The waits of the script, as soon as there are this many. */
export async function waitsOf(page: Page, count: number): Promise<unknown> {
  void await page.waitForFunction((wanted) => {
    const waits: unknown = Reflect.get(globalThis, "waits");
    return Array.isArray(waits) && waits.length >= wanted;
  }, count);
  return await page.evaluate((): unknown => Reflect.get(globalThis, "waits"));
}
