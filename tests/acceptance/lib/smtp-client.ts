/**
 * A small SMTP client. It runs in a test client on the mail network:
 * `node smtp-client.ts` reads one `SmtpRequest` from stdin and writes one `SmtpResult` to stdout.
 * It sends exactly what the test asks for, also wrong input.
 */
import { connect as connectTcp, type Socket } from "node:net";
import { text } from "node:stream/consumers";
import { setTimeout as sleep } from "node:timers/promises";
import { connect as connectTls, type ConnectionOptions, type TLSSocket } from "node:tls";
import { pathToFileURL } from "node:url";

/** What the client offers in the TLS handshake. An empty object is the default of Node.js. */
export interface TlsOffer {
  readonly groups?: string;
  readonly version?: "TLSv1.1" | "TLSv1.2" | "TLSv1.3";
}

export interface SmtpRequest {
  readonly host: string;
  readonly port?: number;
  /** Complete commands before `MAIL`. */
  readonly commands?: readonly string[];
  readonly from: string;
  readonly recipients: readonly string[];
  /** Complete `RCPT` commands after these recipients, one byte for each character. For forms that `recipients` cannot send. */
  readonly recipientCommands?: readonly string[];
  /** Complete message, lines with CRLF. Without it, the session ends after the recipients. */
  readonly message?: string;
  readonly startTls?: TlsOffer;
  /** Bytes that the client announces with the parameter SIZE (RFC 1870). */
  readonly announcedSize?: number;
  /** Milliseconds between the last recipient and the message. */
  readonly pause?: number;
  /** Milliseconds between two tries. The client sends the same message a second time in the same session. */
  readonly repeatAfter?: number;
  /** Milliseconds for each reply. */
  readonly timeout?: number;
}

/** The replies to one message. */
export interface Transaction {
  /** Time of the start, in milliseconds since 1970. */
  readonly startAt?: number;
  readonly mail: string;
  readonly recipients: string[];
  /** Times of the last reply to a recipient and of the start of the message, in milliseconds since 1970. */
  readonly recipientsAt?: number;
  readonly dataAt?: number;
  /** The final reply. Absent if no recipient was accepted, or if the request has no message. */
  readonly data?: string;
}

/** With `repeatAfter`, the replies to the second try are here, and those to the first one in `firstTry`. */
export interface SmtpResult extends Transaction {
  readonly greeting: string;
  readonly ehlo: string;
  /** Version and key exchange, e.g. `TLSv1.3 X25519MLKEM768`. */
  readonly tls?: string;
  /** Replies to `commands`. */
  readonly commands: string[];
  readonly firstTry?: Transaction;
  /** The reply `421`, at any step. The server then closed the connection (RFC 5321, section 3.8). */
  readonly shutDown?: string;
  /** Absent if the session ended without an error. */
  readonly error?: string;
}

type Changeable<Type> = { -readonly [key in keyof Type]: Type[key] };

/** Reads complete replies, also those with several lines. */
export class Session {
  #socket: Socket;
  #buffer = "";
  /** Why the server can send nothing more. */
  #end: Error | undefined;
  #wake: (() => void) | undefined;
  readonly #timeout: number;
  /** The reply `421`, after which the server closed the connection. */
  shutDown: string | undefined;

  constructor(socket: Socket, timeout: number) {
    this.#socket = this.#watch(socket);
    this.#timeout = timeout;
  }

  async reply(): Promise<string> {
    const deadline = AbortSignal.timeout(this.#timeout);
    let end = Session.#endOfReply(this.#buffer);
    while (end === -1) {
      // oxlint-disable-next-line no-await-in-loop -- each part of a reply comes after the one before it.
      await this.#more(deadline);
      end = Session.#endOfReply(this.#buffer);
    }
    const reply = this.#buffer.slice(0, end).trimEnd();
    this.#buffer = this.#buffer.slice(end);
    if (reply.startsWith("421")) {
      while (this.#end === undefined) {
        // oxlint-disable-next-line no-await-in-loop -- the end comes after the reply.
        await this.#more(deadline);
      }
      this.shutDown = reply;
      throw new Error("the server ended the session");
    }
    return reply;
  }

  async command(line: string): Promise<string> {
    void this.#socket.write(`${line}\r\n`);
    return await this.reply();
  }

  /** Sends a command that has only one correct reply. Another reply is an error of the session. */
  async expect(line: string, code: string): Promise<void> {
    const reply = await this.command(line);
    if (!reply.startsWith(code)) {
      throw new Error(`${line}: ${reply}`);
    }
  }

  /** Sends one byte for each character, so a test can send bytes that are no UTF-8. */
  async bytes(line: string): Promise<string> {
    void this.#socket.write(`${line}\r\n`, "latin1");
    return await this.reply();
  }

  async startTls(offer: TlsOffer): Promise<string> {
    const { promise, resolve, reject } = Promise.withResolvers<TLSSocket>();
    void this.#socket.removeAllListeners("data");
    // The gateway has a certificate of the test CA. A sending server does not check it.
    const options: ConnectionOptions = { socket: this.#socket, rejectUnauthorized: false };
    if (offer.groups !== undefined) {
      options.ecdhCurve = offer.groups;
    }
    if (offer.version !== undefined) {
      options.minVersion = offer.version;
      options.maxVersion = offer.version;
      // OpenSSL refuses TLS 1.1 itself at a higher level. The test needs the answer of the gateway.
      options.ciphers = "DEFAULT@SECLEVEL=0";
    }
    const socket = connectTls(options, () => {
      resolve(socket);
    });
    void socket.once("error", reject);
    this.#socket = this.#watch(await promise);
    const info = socket.getEphemeralKeyInfo();
    return `${socket.getProtocol() ?? "none"} ${info !== null && "name" in info ? (info.name ?? "") : ""}`;
  }

  close(): void {
    void this.#socket.destroy();
  }

  /** Keeps each reply and the end of the connection, also while nobody waits for it. */
  #watch<Kind extends Socket>(socket: Kind): Kind {
    void socket.on("data", (chunk: Buffer) => {
      this.#buffer += chunk.toString("latin1");
      this.#wake?.();
    });
    const end = (error: Error): void => {
      this.#end ??= error;
      this.#wake?.();
    };
    void socket.on("error", end);
    void socket.on("close", () => {
      end(new Error("connection closed"));
    });
    return socket;
  }

  /** Waits until the server sends something. */
  async #more(deadline: AbortSignal): Promise<void> {
    if (this.#end !== undefined) {
      throw this.#end;
    }
    const { promise, resolve } = Promise.withResolvers<void>();
    this.#wake = resolve;
    deadline.addEventListener("abort", () => {
      resolve();
    }, { once: true });
    await promise;
    if (deadline.aborted) {
      throw new Error("no reply in time");
    }
  }

  static #endOfReply(buffer: string): number {
    const last = /^\d{3}(?: .*)?\r?\n/mu.exec(buffer);
    return last === null ? -1 : last.index + last[0].length;
  }
}

function accepted(reply: string): boolean {
  return reply.startsWith("2");
}

/** One recipient after the other, as a mail server does. */
async function sendRecipients(session: Session, request: SmtpRequest, result: Transaction): Promise<void> {
  for (const recipient of request.recipients) {
    // oxlint-disable-next-line no-await-in-loop -- SMTP sends one command after the other.
    void result.recipients.push(await session.command(`RCPT TO:<${recipient}>`));
  }
  for (const command of request.recipientCommands ?? []) {
    // oxlint-disable-next-line no-await-in-loop -- SMTP sends one command after the other.
    void result.recipients.push(await session.bytes(command));
  }
}

/** The message has one character for each byte, or it is ASCII. */
export async function sendMessage(session: Session, message: string): Promise<string> {
  const go = await session.command("DATA");
  if (!go.startsWith("354")) {
    return go;
  }
  // A line that starts with a dot gets a second one (RFC 5321, section 4.5.2).
  const body = message.replaceAll(/^\./gmu, "..");
  return await session.bytes(`${body}${body.endsWith("\r\n") ? "" : "\r\n"}.`);
}

async function transact(session: Session, request: SmtpRequest, result: Changeable<Transaction>): Promise<void> {
  result.startAt = Date.now();
  const size = request.announcedSize === undefined ? "" : ` SIZE=${request.announcedSize}`;
  result.mail = await session.command(`MAIL FROM:<${request.from}>${size}`);
  await sendRecipients(session, request, result);
  result.recipientsAt = Date.now();
  if (request.pause !== undefined) {
    await sleep(request.pause);
  }
  if (request.message !== undefined && result.recipients.some(accepted)) {
    result.dataAt = Date.now();
    result.data = await sendMessage(session, request.message);
  }
}

async function talk(session: Session, request: SmtpRequest, result: Changeable<SmtpResult>): Promise<void> {
  result.greeting = await session.reply();
  result.ehlo = await session.command("EHLO client.outside.example");
  if (request.startTls !== undefined) {
    await session.expect("STARTTLS", "220");
    result.tls = await session.startTls(request.startTls);
    result.ehlo = await session.command("EHLO client.outside.example");
  }
  for (const command of request.commands ?? []) {
    // oxlint-disable-next-line no-await-in-loop -- SMTP sends one command after the other.
    void result.commands.push(await session.command(command));
  }
  if (request.repeatAfter !== undefined) {
    const firstTry: Changeable<Transaction> = { mail: "", recipients: [] };
    result.firstTry = firstTry;
    await transact(session, request, firstTry);
    await session.expect("RSET", "250");
    await sleep(request.repeatAfter);
  }
  await transact(session, request, result);
  await session.expect("QUIT", "221");
}

export async function send(request: SmtpRequest): Promise<SmtpResult> {
  const result: Changeable<SmtpResult> = { greeting: "", ehlo: "", commands: [], mail: "", recipients: [] };
  const session = new Session(connectTcp(request.port ?? 25, request.host), request.timeout ?? 30_000);
  try {
    await talk(session, request, result);
  } catch (error) {
    if (session.shutDown === undefined) {
      result.error = error instanceof Error ? error.message : String(error);
    } else {
      result.shutDown = session.shutDown;
    }
  } finally {
    session.close();
  }
  return result;
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- lib/mail.ts writes this value.
  const requests = JSON.parse(await text(process.stdin)) as SmtpRequest[];
  // All sessions run at the same time.
  void process.stdout.write(JSON.stringify(await Promise.all(requests.map(async (request) => await send(request)))));
}
