/**
 * A next hop with faults that Mailpit cannot show. It runs on the mail network, and gives each command to Mailpit in "next-hop-1".
 * - Port 2525 does not offer 8BITMIME (RFC 6152), so Postfix converts 8-bit text before it sends the message. It does not offer
 *   SMTPUTF8 either, because Postfix then takes 8BITMIME for offered.
 * - Each other port offers STARTTLS (RFC 3207), but refuses this command.
 */
import { execFileSync } from "node:child_process";
import { connect, createServer, type Socket } from "node:net";
import { TLSSocket } from "node:tls";

/** The replies to STARTTLS. */
const replies: Readonly<Record<number, string>> = {
  2501: "501 5.5.4 Syntax error",
  2502: "502 5.5.1 STARTTLS is not available",
  2525: "220 2.0.0 Ready",
  2554: "554 5.7.3 Unable to initialize security subsystem",
};

const names = ["-subj", "/CN=next-hop-limited.f2.test", "-days", "3650"];
const pem = execFileSync(
  "openssl",
  ["req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-noenc", ...names, "-keyout", "-", "-out", "-"],
  { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] },
);

function serve(client: Socket, port: number): void {
  const mailpit = { host: "next-hop-1", port: 1025 } as const;
  const server = connect(mailpit);
  let visible: Socket = client;
  const end = (): void => {
    void visible.destroy();
    void client.destroy();
    void server.destroy();
  };
  const listen = (): void => {
    void visible.on("data", (data: Buffer) => {
      if (!/^STARTTLS\r\n$/iu.test(data.toString("latin1"))) {
        void server.write(data);
        return;
      }
      const reply = replies[port] ?? "";
      void client.write(`${reply}\r\n`);
      if (reply.startsWith("220")) {
        void client.removeAllListeners("data");
        visible = new TLSSocket(client, { isServer: true, key: pem, cert: pem });
        void visible.on("error", end);
        listen();
      }
    });
  };
  listen();
  void server.on("data", (data: Buffer) => {
    void visible.write(data.toString("latin1").replace("250-8BITMIME\r\n250 SMTPUTF8\r\n", "250 HELP\r\n"), "latin1");
  });
  for (const socket of [client, server]) {
    void socket.on("error", end);
    void socket.on("close", end);
  }
}

for (const port of Object.keys(replies).map(Number)) {
  void createServer((client) => {
    serve(client, port);
  }).listen(port);
}
