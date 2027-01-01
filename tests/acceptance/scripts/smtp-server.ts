import { execFileSync } from "node:child_process";
import { once } from "node:events";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import net from "node:net";
import { syncBuiltinESMExports } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { mock } from "node:test";
import { TLSSocket, type TLSSocketOptions } from "node:tls";

/**
 * The reply to a complete line, or to the first word of a line. Each other line gets `250 ok`.
 * After the reply `421`, the server closes the connection. With an empty reply, it closes the connection at once. With null, it says nothing.
 */
export type Replies = Readonly<Record<string, string | null>>;

const usual: Replies = { DATA: "354 go on", QUIT: "221 bye", STARTTLS: "220 go on" };

/** A certificate that no client must trust, for `startTls` of the server. */
function newCertificate(): Pick<TLSSocketOptions, "key" | "cert"> {
  const folder = mkdtempSync(join(tmpdir(), "f2-certificate-"));
  const [key, cert] = [join(folder, "tls.key"), join(folder, "tls.crt")];
  try {
    void execFileSync("openssl", [
      "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", key, "-out", cert, "-days", "1", "-subj", "/CN=test",
    ], { stdio: "pipe" });
    return { key: readFileSync(key), cert: readFileSync(cert) };
  } finally {
    rmSync(folder, { recursive: true });
  }
}

/** A small SMTP server on this machine. It gives fixed replies, and keeps each line that it gets. */
export class SmtpServer {
  readonly lines: string[] = [];
  readonly #replies: Replies;
  readonly #tls: TLSSocketOptions;
  readonly #server: net.Server;

  /** Without a greeting, the client speaks first, as a proxy does. `groups` has the key exchanges that the server takes. */
  constructor(replies: Replies = {}, { greeting = "220 test", groups = "" } = {}) {
    this.#replies = { ...usual, ...replies };
    this.#tls = groups === "" ? {} : { ...newCertificate(), ecdhCurve: groups };
    this.#server = net.createServer((socket) => {
      if (greeting !== "") {
        void socket.write(`${greeting}\r\n`);
      }
      this.#listenTo(socket);
    });
  }

  /** Starts the server, and gives its port. */
  async start(): Promise<number> {
    void this.#server.listen(0, "127.0.0.1");
    void await once(this.#server, "listening");
    const address = this.#server.address();
    return typeof address === "object" ? (address?.port ?? 0) : 0;
  }

  stop(): void {
    void this.#server.close();
  }

  #listenTo(socket: net.Socket): void {
    let rest = "";
    let isMessage = false;
    void socket.on("data", (chunk: Buffer) => {
      const lines = `${rest}${chunk.toString("latin1")}`.split("\r\n");
      rest = lines.pop() ?? "";
      for (const line of lines) {
        void this.lines.push(line);
        isMessage &&= line !== ".";
        if (!isMessage) {
          const reply = this.#replyTo(line);
          this.#answer(socket, line, reply);
          isMessage = reply?.startsWith("354") === true;
        }
      }
    });
    // A test can end the connection at any time. The client sees the fault.
    void socket.on("error", () => {
      void socket.destroy();
    });
  }

  #replyTo(line: string): string | null {
    const [word = ""] = line.split(" ");
    const known = [line, word].find((name) => Object.hasOwn(this.#replies, name));
    return known === undefined ? "250 ok" : (this.#replies[known] ?? null);
  }

  #answer(socket: net.Socket, line: string, reply: string | null): void {
    if (reply === null) {
      return;
    }
    if (reply === "" || reply.startsWith("421")) {
      void socket.end(reply === "" ? "" : `${reply}\r\n`);
      return;
    }
    void socket.write(`${reply}\r\n`);
    if (line === "STARTTLS") {
      void socket.removeAllListeners("data");
      this.#listenTo(new TLSSocket(socket, { ...this.#tls, isServer: true }));
    }
  }
}

/** Runs a program with the port of a server, and stops the server after it. */
export async function withServer<Result>(server: SmtpServer, run: (port: number) => Promise<Result>): Promise<Result> {
  const port = await server.start();
  try {
    return await run(port);
  } finally {
    server.stop();
  }
}

/** From now on, each connection of this program goes to the test server. Some programs know only the addresses of the local system. */
export function connectOnlyTo(port: number): void {
  const connect = net.createConnection;
  void mock.method(net, "connect", () => connect(port, "127.0.0.1"));
  syncBuiltinESMExports();
}
