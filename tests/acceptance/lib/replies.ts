import { expect } from "@playwright/test";
import type { SmtpResult } from "./smtp-client.ts";

/** The replies of contracts/smtp-replies.md. */
export const accepted = /^250 2\.0\.0 /u;
export const gtube = "550 5.7.1 Gtube pattern";
export const spam = "550 5.7.1 Spam message rejected";
export const tooComplex = "550 5.7.1 Message too complex to check";
export const gtubeOrTooComplex = /^550 5\.7\.1 (?:Gtube pattern|Message too complex to check)$/u;
export const relayDenied = /^550 5\.7\.1 .*Relay access denied$/u;
export const tryAgain = /^451 4\.3\.0 (?:.*: )?Service unavailable - try again later$/u;
/** The connection then closes, so the client starts a new session. */
export const closing = /^421 4\.3\.0 Service unavailable - try again later$/u;
export const noSettings = /^451 4\.3\.0 (?:Settings not available|(?:.*: )?Service unavailable - try again later)$/u;

/** FR-043: names of internal parts and addresses of the pod and service networks. */
const internal = /smtp-access|content-filter|config-|admin-ui|postgres|rspamd|milter|socketmap|policy|\b10\.4[23]\.|\.svc\b/iu;

function repliesOf(result: SmtpResult): string[] {
  // Without a reply to `MAIL`, the session ended before.
  return [result.mail, ...result.recipients, result.data ?? "", result.shutDown ?? ""].filter((reply) => reply !== "");
}

/** The first refusal of a session with one recipient. It fails if the message got `250`. */
export function refusalOf(result: SmtpResult): string {
  expect(result.data ?? "", "never 250 for the message").not.toMatch(/^2/u);
  expect(result.error, "the session ended in order").toBeUndefined();
  const refusals = repliesOf(result).filter((reply) => !reply.startsWith("2"));
  expect(refusals.length).toBeGreaterThan(0);
  for (const reply of refusals) {
    // RFC 3463: the first digit of both codes is the same.
    expect(reply).toMatch(/^(?:4\d\d 4|5\d\d 5)\.\d{1,3}\.\d{1,3} \S/u);
    expect(reply).not.toMatch(internal);
  }
  return refusals[0] ?? "";
}
