import { expect } from "@playwright/test";
import type { SmtpResult } from "./smtp-client.ts";

export * from "./reply-texts.ts";

function repliesOf(result: SmtpResult): string[] {
  // Without a reply to `MAIL`, the session ended before.
  return [result.mail, ...result.recipients, result.data ?? "", result.shutDown ?? ""].filter((reply) => reply !== "");
}

/** The first refusal of a session with one recipient. It fails if the message got `250`. */
export function refusalOf(result: SmtpResult): string {
  /** FR-043: names of internal parts and addresses of the pod and service networks. */
  const internal = /smtp-access|content-filter|config-|admin-ui|postgres|rspamd|milter|socketmap|policy|\b10\.4[23]\.|\.svc\b/iu;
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
