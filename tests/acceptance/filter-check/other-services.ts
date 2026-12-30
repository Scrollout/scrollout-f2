/** The two servers of the filter check next to smtp-access: one plays config-read, and one compares the calls of Rspamd. */
import { readFileSync } from "node:fs";
import { createServer, request as call, type IncomingMessage, type ServerResponse } from "node:http";
import { buffer } from "node:stream/consumers";

export interface PublishedDomain {
  readonly domain: string;
  readonly nextHop: { readonly host: string; readonly port: number };
  readonly spamLevel: number;
}

/** Plays config-read for smtp-access: one published revision. */
export function publishSettings(domains: readonly PublishedDomain[]): void {
  const answers: Readonly<Record<string, unknown>> = {
    "/publishedRevisions": { current: 1, newestApplied: 1, revisions: [1], refused: [] },
    "/publishedRevisions/1": { formatVersion: 1, revision: 1, domains },
  };
  void createServer((request, response) => {
    const answer = answers[request.url ?? ""];
    void response.writeHead(answer === undefined ? 404 : 200, { "Content-Type": "application/json" });
    void response.end(JSON.stringify(answer ?? {}));
  }).listen(8081);
}

const isText = (value: unknown): boolean => typeof value === "string";

function isEnvelope(body: string): boolean {
  /** The fields of MessageEnvelope in contracts/message-settings.tsp. Each one can be absent. */
  const fields: Readonly<Record<string, (value: unknown) => boolean>> = {
    revision: isText,
    recipients: (value) => Array.isArray(value) && value.every((recipient) => isText(recipient)),
  };
  const envelope: unknown = JSON.parse(body);
  return typeof envelope === "object" && envelope !== null && Object.entries(envelope).every(([name, value]) => fields[name]?.(value) === true);
}

const endpointOf = ({ method, url, headers }: Readonly<IncomingMessage>): string => [method, url, headers["content-type"]].join(" ");

function passOn({ method = "", url = "", headers }: Readonly<IncomingMessage>, content: Readonly<Buffer>, response: ServerResponse): void {
  void call({ host: "smtp-access.f2.test", port: 20_080, method, path: url, headers }, (answer) => {
    void response.writeHead(answer.statusCode ?? 502, answer.headers);
    void answer.pipe(response);
  }).on("error", () => {
    void response.destroy();
  }).end(content);
}

/**
 * Stands between Rspamd and smtp-access, and compares each call of the real Rspamd with contracts/message-settings.tsp.
 * The contract test of smtp-access uses the same example, so both sides follow one contract.
 */
export class MessageSettings {
  readonly #example = JSON.stringify(JSON.parse(readFileSync("/contracts/message-settings.example.json", "utf8")));
  readonly #faults = new Set<string>();
  #hasExample = false;
  #isAway = false;

  /** Passes each call on to smtp-access, and the answer back to Rspamd. */
  listen(): void {
    void createServer((request, response) => {
      void this.#answer(request, response);
    }).listen(20_090);
  }

  /** From now on, no message gets its settings. */
  goAway(): void {
    this.#isAway = true;
  }

  async #answer(request: IncomingMessage, response: ServerResponse): Promise<void> {
    const content = await buffer(request);
    const body = content.toString();
    if (endpointOf(request) !== "POST /messageSettings application/json" || !isEnvelope(body)) {
      void this.#faults.add(`${endpointOf(request)} ${body}`);
    }
    this.#hasExample ||= body === this.#example;
    if (this.#isAway) {
      void response.writeHead(503).end();
    } else {
      passOn(request, content, response);
    }
  }

  /** The calls that break the contract. The first message of the check is the one of the example. */
  faults(): readonly string[] {
    return this.#hasExample ? [...this.#faults] : [`No call was like the example: ${this.#example}`, ...this.#faults];
  }
}
