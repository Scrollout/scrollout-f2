import { runIn, system, type Container, type TestClient } from "./system.ts";
import type { SmtpRequest, SmtpResult } from "./smtp-client.ts";

export type Mail = Omit<SmtpRequest, "host">;
export type NextHop = Extract<Container, "next-hop-1" | "next-hop-2" | "next-hop-plain" | "outside-mail">;

/** Sends messages to the gateway from a client on the mail network, all at the same time. */
export async function sendMails(mails: readonly Mail[], client: TestClient = "client-1"): Promise<SmtpResult[]> {
  const requests: SmtpRequest[] = mails.map((mail) => ({ host: system.mailAddress, ...mail }));
  const output = await runIn(client, ["node", "/tests/lib/smtp-client.ts"], {
    input: JSON.stringify(requests),
    timeout: 180_000,
  });
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- smtp-client.ts writes this value.
  return JSON.parse(output) as SmtpResult[];
}

export async function sendMail(mail: Mail, client: TestClient = "client-1"): Promise<SmtpResult> {
  const [result] = await sendMails([mail], client);
  if (result === undefined) {
    throw new Error("the mail client gave no result");
  }
  return result;
}

export interface ReceivedMail {
  readonly ID: string;
  readonly Subject: string;
  readonly To: readonly { readonly Address: string }[];
}

/** Asks the API of a receiving server from a client, because only the mail network reaches it. */
async function mailpit(server: NextHop, path: string, method: "GET" | "DELETE" = "GET"): Promise<string> {
  const script = "const [u, m] = process.argv.slice(1); process.stdout.write(await (await fetch(u, { method: m })).text())";
  const url = `http://${server}:8025${path}`;
  return await runIn("client-1", ["node", "--input-type=module", "--eval", script, url, method]);
}

/** Messages with this text in the subject that a server received, newest first. */
export async function receivedMails(server: NextHop, subject: string): Promise<ReceivedMail[]> {
  const query = encodeURIComponent(`subject:"${subject}"`);
  const output = await mailpit(server, `/api/v1/search?limit=500&query=${query}`);
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- format of the Mailpit API.
  return (JSON.parse(output) as { messages: ReceivedMail[] }).messages;
}

/** The complete message as the server received it. */
export async function rawMail(server: NextHop, id: string): Promise<string> {
  return await mailpit(server, `/api/v1/message/${id}/raw`);
}
