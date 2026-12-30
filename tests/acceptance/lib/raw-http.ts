import { text as readText } from "node:stream/consumers";
import { connect } from "node:tls";

/** Sends a text as it is, because `fetch` sends only correct HTTP. The server must close the connection after its answer. */
export async function sendRaw(host: string, text: string): Promise<Response> {
  const limit = 10_000;
  const socket = connect({ host, port: 443, servername: host, ALPNProtocols: ["http/1.1"], timeout: limit });
  void socket.on("timeout", () => {
    void socket.destroy(new Error(`${host} does not end the connection`));
  });
  void socket.write(text);
  // "Continue" is not the answer yet.
  const answer = (await readText(socket)).replace(/^HTTP\/1\.1 100 .*\r\n\r\n/u, "");
  const [head = "", ...body] = answer.split("\r\n\r\n");
  const [start = "", ...lines] = head.split("\r\n");
  const status = Number(/^HTTP\/1\.1 (?<status>\d{3})/u.exec(start)?.groups?.["status"]);
  const headers = lines.map((line): [string, string] => {
    const colon = line.indexOf(":");
    return [line.slice(0, colon), line.slice(colon + 1).trim()];
  });
  return new Response(body.join("\r\n\r\n"), { status, headers });
}
