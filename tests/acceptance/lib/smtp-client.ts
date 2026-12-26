/**
 * A small SMTP client. It runs in a test client on the mail network:
 * `node smtp-client.ts` reads one `SmtpRequest` from stdin and writes one `SmtpResult` to stdout.
 * It sends exactly what the test asks for, also wrong input.
 */
import { connect as connectTcp, type Socket } from "node:net";
import { text } from "node:stream/consumers";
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
  readonly from: string;
  readonly recipients: readonly string[];
  /** Complete message, lines with CRLF. Without it, the session ends after the recipients. */
  readonly message?: string;
  readonly startTls?: TlsOffer;
  /** Milliseconds for each reply. */
  readonly timeout?: number;
}

export interface SmtpResult {
  readonly greeting: string;
  readonly ehlo: string;
  /** Version and key exchange, e.g. `TLSv1.3 X25519MLKEM768`. */
  readonly tls?: string;
  readonly mail: string;
  readonly recipients: string[];
  /** The final reply. Absent if no recipient was accepted, or if the request has no message. */
  readonly data?: string;
  /** Absent if the session ended without an error. */
  readonly error?: string;
}

type Result = { -readonly [key in keyof SmtpResult]: SmtpResult[key] };

/** Reads complete replies, also those with several lines. */
class Session {
  #socket: Socket;
  #buffer = "";
  readonly #timeout: number;

  constructor(socket: Socket, timeout: number) {
    this.#socket = socket;
    this.#timeout = timeout;
  }

  async reply(): Promise<string> {
    const deadline = AbortSignal.timeout(this.#timeout);
    let end = Session.#endOfReply(this.#buffer);
    while (end === -1) {
      // oxlint-disable-next-line no-await-in-loop -- each part of a reply comes after the one before it.
      this.#buffer += await this.#read(deadline);
      end = Session.#endOfReply(this.#buffer);
    }
    const reply = this.#buffer.slice(0, end).trimEnd();
    this.#buffer = this.#buffer.slice(end);
    return reply;
  }

  async command(line: string): Promise<string> {
    this.#socket.write(`${line}\r\n`);
    return await this.reply();
  }

  async startTls(offer: TlsOffer): Promise<string> {
    const { promise, resolve, reject } = Promise.withResolvers<TLSSocket>();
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
    socket.once("error", reject);
    this.#socket = await promise;
    const info = socket.getEphemeralKeyInfo();
    return `${socket.getProtocol() ?? "none"} ${info !== null && "name" in info ? (info.name ?? "") : ""}`;
  }

  close(): void {
    this.#socket.destroy();
  }

  async #read(signal: AbortSignal): Promise<string> {
    const { promise, resolve, reject } = Promise.withResolvers<string>();
    const socket = this.#socket;
    const onData = (chunk: Buffer): void => {
      resolve(chunk.toString("latin1"));
    };
    const onError = (error: Error): void => {
      reject(error);
    };
    const onClose = (): void => {
      reject(new Error("connection closed"));
    };
    const onAbort = (): void => {
      reject(new Error("no reply in time"));
    };
    socket.once("data", onData).once("error", onError).once("close", onClose);
    signal.addEventListener("abort", onAbort, { once: true });
    try {
      return await promise;
    } finally {
      socket.off("data", onData).off("error", onError).off("close", onClose);
      signal.removeEventListener("abort", onAbort);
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
async function sendRecipients(session: Session, request: SmtpRequest, result: Result): Promise<void> {
  for (const recipient of request.recipients) {
    // oxlint-disable-next-line no-await-in-loop -- SMTP sends one command after the other.
    result.recipients.push(await session.command(`RCPT TO:<${recipient}>`));
  }
}

async function sendMessage(session: Session, message: string): Promise<string> {
  const go = await session.command("DATA");
  if (!go.startsWith("354")) {
    return go;
  }
  // A line that starts with a dot gets a second one (RFC 5321, section 4.5.2).
  const body = message.replaceAll(/^\./gmu, "..");
  return await session.command(`${body}${body.endsWith("\r\n") ? "" : "\r\n"}.`);
}

async function talk(session: Session, request: SmtpRequest, result: Result): Promise<void> {
  result.greeting = await session.reply();
  result.ehlo = await session.command("EHLO client.outside.example");
  if (request.startTls !== undefined) {
    await session.command("STARTTLS");
    result.tls = await session.startTls(request.startTls);
    result.ehlo = await session.command("EHLO client.outside.example");
  }
  result.mail = await session.command(`MAIL FROM:<${request.from}>`);
  await sendRecipients(session, request, result);
  if (request.message !== undefined && result.recipients.some(accepted)) {
    result.data = await sendMessage(session, request.message);
  }
  await session.command("QUIT");
}

export async function send(request: SmtpRequest): Promise<SmtpResult> {
  const result: Result = { greeting: "", ehlo: "", mail: "", recipients: [] };
  const session = new Session(connectTcp(request.port ?? 25, request.host), request.timeout ?? 30_000);
  try {
    await talk(session, request, result);
  } catch (error) {
    result.error = error instanceof Error ? error.message : String(error);
  } finally {
    session.close();
  }
  return result;
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- lib/mail.ts writes this value.
  const requests = JSON.parse(await text(process.stdin)) as SmtpRequest[];
  // All sessions run at the same time.
  process.stdout.write(JSON.stringify(await Promise.all(requests.map(async (request) => await send(request)))));
}
