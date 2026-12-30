/**
 * `node scan-ports.ts <address>...` tries each TCP port of each address from this machine.
 * It writes the open ones as JSON: `{"192.0.2.1": [25]}`.
 */
import { connect } from "node:net";

async function isOpen(host: string, port: number): Promise<boolean> {
  const timeout = 1000;
  /** Answers that prove a closed port. */
  const closed = new Set(["ECONNREFUSED", "ECONNRESET", "EHOSTUNREACH"]);
  const { promise, resolve, reject } = Promise.withResolvers<boolean>();
  const socket = connect({ host, port });
  const finish = (open: boolean): void => {
    clearTimeout(timer);
    void socket.destroy();
    resolve(open);
  };
  const timer = setTimeout(finish, timeout, false);
  void socket.once("connect", () => {
    finish(true);
  });
  void socket.once("error", (error: NodeJS.ErrnoException) => {
    if (error.code !== undefined && closed.has(error.code)) {
      finish(false);
    } else {
      // E.g. no free file or no route: the scan did not test this port.
      reject(error);
    }
  });
  return await promise;
}

async function openPorts(host: string): Promise<number[]> {
  const lastPort = 65_535;
  const parallel = 4096;
  const open: number[] = [];
  for (let first = 1; first <= lastPort; first += parallel) {
    const ports = Array.from({ length: Math.min(parallel, lastPort - first + 1) }, (_, index) => first + index);
    // oxlint-disable-next-line no-await-in-loop -- a limit for the open files of this process.
    const results = await Promise.all(ports.map(async (port) => await isOpen(host, port)));
    void open.push(...ports.filter((_, index) => results[index] === true));
  }
  return open;
}

const hosts = process.argv.slice(2);
const results = await Promise.all(hosts.map(async (host) => [host, await openPorts(host)] as const));
void process.stdout.write(JSON.stringify(Object.fromEntries(results)));
