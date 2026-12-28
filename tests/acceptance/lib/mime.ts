import { randomInt, randomUUID } from "node:crypto";

/** The line of GTUBE. It has 68 bytes. */
export const gtubeLine = "XJS*C4JDBQADN1.NSBN3*2IDNEN*GTUBE-STANDARD-ANTI-UBE-TEST-EMAIL*C.34X";

/** One line of a clean text. */
export const cleanLine = "Hello, the meeting starts at ten.";

const cleanText = `Content-Type: text/plain; charset=utf-8\r\n\r\n${cleanLine}\r\n`;

/** The headers of a clean message, without the type of its content. */
function headers(recipient: string): string {
  return [
    "From: Sender <sender@outside.example>",
    `To: <${recipient}>`,
    "Subject: notes for the meeting",
    `Date: ${new Date().toUTCString().replace("GMT", "+0000")}`,
    `Message-ID: <${randomUUID()}@outside.example>`,
    "MIME-Version: 1.0",
    "",
  ].join("\r\n");
}

/** `parts` have their own headers. Without `isComplete`, the end of the multipart is absent. */
function multipart(recipient: string, parts: readonly string[], isComplete = true): string {
  const text = parts.map((part) => `--b\r\n${part}`).join("");
  return `${headers(recipient)}Content-Type: multipart/mixed; boundary=b\r\n\r\n${text}${isComplete ? "--b--\r\n" : ""}`;
}

/** Messages that differ from a clean one only in their form. */
export const forms = {
  manyParts: (recipient: string, count: number): string => multipart(recipient, Array.from({ length: count }, () => "\r\nhi\r\n")),
  nestedParts: (recipient: string, depth: number): string => {
    const levels = Array.from({ length: depth }, (_, index) => index);
    const starts = levels.map((level) => `Content-Type: multipart/mixed; boundary=n${level}\r\n\r\n--n${level}\r\n`);
    const ends = levels.toReversed().map((level) => `--n${level}--\r\n`);
    return `${headers(recipient)}${starts.join("")}${cleanText}${ends.join("")}`;
  },
  withoutEnd: (recipient: string): string => multipart(recipient, [cleanText], false),
  spaceBeforeColon: (recipient: string): string => `${headers(recipient).replace("Subject:", "Subject :")}${cleanText}`,
} as const;

/** The last line of a text belongs to the boundary after it. */
export function gtubeAsOnlyText(recipient: string): string {
  return multipart(recipient, [`Content-Type: text/plain; charset=utf-8\r\n\r\n${gtubeLine}\r\n`]);
}

/** A message with one text. Without a type, the header is absent. */
export function textOfType(recipient: string, type: string | undefined, text: string): string {
  return `${headers(recipient)}${type === undefined ? "" : `Content-Type: ${type}\r\n`}\r\n${text}\r\n`;
}

/** A clean text, and then a second part of this type. */
export function secondPartOfType(recipient: string, type: string, text: string): string {
  return multipart(recipient, [cleanText, `Content-Type: ${type}\r\n\r\n${text}\r\n`]);
}

/** Rspamd itself does not look for GTUBE in a text over 8 KiB. */
export function gtubeInLongText(recipient: string): string {
  const lines = "The meeting starts at ten, and each person brings one page of notes.\r\n".repeat(150);
  return `${headers(recipient)}Content-Type: text/plain; charset=utf-8\r\n\r\n${lines}${gtubeLine}\r\n${lines}`;
}

/** A message with this number of different links, and one more line at its end. */
export function manyLinks(recipient: string, count: number, lastLine: string): string {
  const links = Array.from({ length: count }, (_, index) => `http://www${index}.example.net/p\r\n`).join("");
  return `${headers(recipient)}Content-Type: text/plain; charset=utf-8\r\n\r\nHello,\r\n${links}${lastLine}\r\n`;
}

/** The weights of this message add up to 9.5 with Rspamd 4.3.4, but the binary sum is slightly lower. */
export function messageAtLimit(): { readonly id: string; readonly text: string } {
  const id = String(randomInt(1e12, 9e12));
  const lines = [
    "From: S <s@outside.example>",
    "Subject:",
    `Message-ID: <${id}>`,
    "Content-Type: text/html; charset=utf-8",
    "",
    "see http://1.2.3.4/x",
    "",
  ];
  return { id, text: lines.join("\r\n") };
}
