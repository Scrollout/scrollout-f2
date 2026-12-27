import { connect, type ConnectionOptions } from "node:tls";
import { expect, test } from "@playwright/test";
import { sendMail, sendMails } from "./lib/mail.ts";
import { kubectl, runIn, runInNetworkOf, system, type TestClient } from "./lib/system.ts";

/** Changes the routes of a client, so only this file uses this client in the parallel parts. */
const client: TestClient = "client-2";

async function openPorts(...addresses: string[]): Promise<Record<string, number[]>> {
  const output = await runIn(client, ["node", "/tests/lib/scan-ports.ts", ...addresses], { timeout: 100_000 });
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- scan-ports.ts writes this value.
  return JSON.parse(output) as Record<string, number[]>;
}

async function route(action: "add" | "del", network: string): Promise<void> {
  await runIn(client, ["busybox", "ip", "route", action, network, "via", system.mailAddress]);
}

interface Handshake {
  readonly protocol: string | null;
  readonly keyExchange: string;
}

/** Opens a TLS connection from the admin network, with a check of the certificate. */
async function handshake(host: string, options: ConnectionOptions = {}): Promise<Handshake> {
  const { promise, resolve, reject } = Promise.withResolvers<Handshake>();
  const socket = connect({ host, port: 443, servername: host, ...options }, () => {
    const info = socket.getEphemeralKeyInfo();
    resolve({ protocol: socket.getProtocol(), keyExchange: info !== null && "name" in info ? (info.name ?? "") : "" });
    socket.destroy();
  });
  socket.once("error", reject);
  return await promise;
}

const adminHosts = [system.adminHost, system.apiHost, system.loginHost];

test.describe("mail network", () => {
  test.describe.configure({ mode: "serial", timeout: 120_000 });

  test("only port 25 answers (FR-018, Q-34)", async () => {
    const open = await openPorts(system.mailAddress);
    expect(open).toEqual({ [system.mailAddress]: [25] });
  });

  test("a route through the node opens no port of the admin network or of a pod (FR-018)", async () => {
    const pods = await kubectl(["get", "pods", "--output", "jsonpath={.items[*].status.podIP}"]);
    const targets = [system.adminAddress, ...new Set(pods.split(" ").filter((address) => address !== ""))];
    const networks = [`${system.adminAddress}/32`, system.podNetwork, system.serviceNetwork];
    await Promise.all(networks.map(async (network) => {
      await route("add", network);
    }));
    try {
      const open = await openPorts(...targets);
      expect(open).toEqual(Object.fromEntries(targets.map((address) => [address, []])));
    } finally {
      await Promise.all(networks.map(async (network) => {
        await route("del", network);
      }));
    }
  });
});

/** What `smtp-access` gets from a port of `config-read`: the status line, or the error of the connection. */
async function answerOfConfigRead(port: number): Promise<string> {
  const address = await kubectl(["get", "pods", "--selector", "app=config-read", "--output", "jsonpath={.items[0].status.podIP}"]);
  // The program fails at each status that is not 2xx, but such a status is an answer too.
  const script = 'wget -S -T 5 -O /dev/null "$1" 2>&1 || true';
  return await runInNetworkOf("smtp-access", ["sh", "-c", script, "sh", `http://${address}:${port}/domains`]);
}

test.describe("pod network", () => {
  test("a part with a right to one port of config-read does not reach the port for the admin proxy", async () => {
    // The right of the mail server. Without this answer, the refusal below would prove nothing.
    expect(await answerOfConfigRead(8081)).toContain("HTTP/1.1 ");
    const refused = await answerOfConfigRead(8080);
    expect(refused).not.toContain("HTTP/1.1 ");
    expect(refused).toContain("Connection reset by peer");
  });
});

test.describe("port 25", () => {
  const session = { from: "sender@outside.example", recipients: [] };

  test("prefers the hybrid key exchange (Q-23)", async () => {
    const [hybrid, classic] = await sendMails(
      [
        { ...session, startTls: { groups: "X25519MLKEM768:X25519" } },
        { ...session, startTls: { groups: "X25519" } },
      ],
      client,
    );
    expect(hybrid).toMatchObject({ tls: "TLSv1.3 X25519MLKEM768" });
    expect(classic).toMatchObject({ tls: "TLSv1.3 X25519" });
  });

  test("refuses TLS 1.1 (Q-15)", async () => {
    const result = await sendMail({ ...session, startTls: { version: "TLSv1.1" } }, client);
    expect(result.ehlo).toContain("STARTTLS");
    expect(result.error).toMatch(/protocol version/iu);
  });
});

test.describe("admin network", () => {
  for (const host of adminHosts) {
    test(`${host} has a certificate for its name and uses TLS 1.3 (FR-019)`, async () => {
      const result = await handshake(host);
      expect(result.protocol).toBe("TLSv1.3");
    });

    test(`${host} prefers the hybrid key exchange (Q-23)`, async () => {
      const hybrid = await handshake(host, { ecdhCurve: "X25519MLKEM768:X25519" });
      expect(hybrid.keyExchange).toBe("X25519MLKEM768");
      const classic = await handshake(host, { ecdhCurve: "X25519" });
      expect(classic.keyExchange).toBe("X25519");
    });

    test(`${host} refuses TLS 1.1 (Q-15)`, async () => {
      const old = handshake(host, {
        minVersion: "TLSv1.1",
        maxVersion: "TLSv1.1",
        ciphers: "DEFAULT@SECLEVEL=0",
      });
      await expect(old).rejects.toThrow(/protocol version/iu);
    });
  }
});
