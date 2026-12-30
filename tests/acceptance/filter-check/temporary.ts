/** Messages that get a temporary reply, each one with this reply (contracts/smtp-replies.md). */
import { afterManyPoints } from "../lib/hidden-text.ts";
import { cleanLine, gtubeAsOnlyText, gtubeInLongText, gtubeLine, manyLinks, partAlone } from "../lib/mime.ts";
import type { Message } from "./mail-path.ts";

export interface WithReply extends Message {
  readonly reply: string;
}

/** Without its settings, no message gets a final reply, also if the filter knows the message as spam (FR-039). */
export function withoutSettings(recipient: string): WithReply[] {
  const texts: Readonly<Record<string, string>> = {
    "a clean mail": partAlone(recipient, `Content-Type: text/plain; charset=utf-8\r\n\r\n${cleanLine}`),
    "GTUBE as the only text": gtubeAsOnlyText(recipient),
    // By default, Rspamd itself rejects GTUBE in a text of 69 bytes to 8 KiB.
    "GTUBE in a small text": partAlone(recipient, `Content-Type: text/plain; charset=utf-8\r\n\r\n${cleanLine}\r\n${gtubeLine}`),
    "GTUBE in a long text": gtubeInLongText(recipient),
    "GTUBE after a rule with many points": afterManyPoints(gtubeLine),
    "too many links": manyLinks(recipient, 11_000, cleanLine),
  };
  return Object.entries(texts).map(([name, text]) => ({ name: `without settings/${name}`, text, levels: [10], reply: "451 4.3.0 Settings not available" }));
}

/** The header is for the rules in test-rules.lua. */
const withHeader = (recipient: string, value: string): string => partAlone(recipient, `X-Test-Reply: ${value}\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n${cleanLine}`);

/** The sender never sees a text of Rspamd about its own checks (FR-040, FR-043). */
export function withoutResult(recipient: string): WithReply[] {
  const texts: Readonly<Record<string, string>> = {
    // The filter itself ends this check after 30 seconds.
    "a check after all rules that does not end": withHeader(recipient, "wait"),
    // The texts of Rspamd 4.3.4 in src/libserver/task.c. The last one is for a message that stopped the filter before.
    "a time limit during the rules": withHeader(recipient, "timeout processing message"),
    "a time limit after the rules": withHeader(recipient, "timeout post-processing message"),
    "a mail that stopped the filter before": withHeader(recipient, "Temporary scan failure, try again later"),
  };
  return Object.entries(texts).map(([name, text]) => ({ name: `without a result/${name}`, text, levels: [10], reply: "451 4.3.0 Service unavailable - try again later" }));
}
