import { randomUUID } from "node:crypto";
import { utf7 } from "./hidden-text.ts";
import { base64 } from "./mime.ts";

/** `message_size_limit` of Postfix, without the header lines that the gateway adds. */
const largest = 26_214_400 - 16_384;

function headers(recipient: string, type: string): string {
  return [
    "From: Sender <sender@outside.example>",
    `To: <${recipient}>`,
    "Subject: large",
    `Date: ${new Date().toUTCString().replace("GMT", "+0000")}`,
    `Message-ID: <${randomUUID()}@outside.example>`,
    "MIME-Version: 1.0",
    `Content-Type: ${type}`,
    "",
  ].join("\r\n");
}

/** A message of the largest size with this line again and again, and then the last line. It has one character for each byte. */
function filled(start: string, line: string, lastLine: string): string {
  return `${start}${line.repeat(Math.floor((largest - start.length - lastLine.length - 2) / line.length))}${lastLine}\r\n`;
}

/** Large messages with a text at their end. */
export const largeForms: Readonly<Record<string, (recipient: string, text: string) => string>> = {
  "a Thai HTML text of 25 MiB": (recipient, text) => {
    /** "The meeting starts at ten." in windows-874, with one byte for each Thai letter. In UTF-8, each one has three bytes. */
    const thaiLine = `${"ประชุมเริ่มเวลาสิบโมง".replaceAll(/./gu, (letter) => String.fromCodePoint((letter.codePointAt(0) ?? 0) - 0x0E_00 + 0xA0))}\r\n`;
    return filled(`${headers(recipient, "text/html; charset=windows-874")}Content-Transfer-Encoding: 8bit\r\n\r\n`, thaiLine, `<p>${text}</p>`);
  },
};

/** A clean text that needs much memory: Rspamd looks for a mail address at each "@". */
export function manySigns(recipient: string): string {
  const start = headers(recipient, "text/plain; charset=utf-8");
  // Each line of Base64 has 78 bytes for 57 bytes of the text.
  const length = Math.floor(((largest - start.length - 100) * 57) / 78);
  return `${start}${base64("a@".repeat(Math.floor(length / 2)))}\r\n`;
}

/** Only the second reading has this text, and it has too many "@" for the memory of the filter. */
export function manySignsInSecondReading(recipient: string, text: string): string {
  const line = `${"a@".repeat(400)}\r\n`;
  return `${headers(recipient, "text/html")}\r\n<meta charset="utf-7"><p>${utf7(text)}</p>\r\n${line.repeat(2600)}`;
}

/** Four names of character sets, and a line that has other ASCII characters with each of them. */
const fourNames = `${["utf-7", "hz-gb-2312", "iso-2022-jp", "iso-2022-kr"].map((name) => `<meta charset=${name}>`).join("")}<p>+ADo- ~{!!~} \u001B$B!!\u001B(B \u000E!!\u000F</p>\r\n`;

function htmlPart(start: string, line: string, size: number): string {
  return `Content-Type: text/html; charset=us-ascii\r\n\r\n${start}${line.repeat(Math.floor(size / line.length))}`;
}

function htmlMail(recipient: string, parts: readonly string[]): string {
  return `${headers(recipient, "multipart/mixed; boundary=c1")}\r\n${parts.map((part) => `--c1\r\n${part}\r\n`).join("")}--c1--\r\n`;
}

const signLine = `${"a@".repeat(400)}\r\n`;

/** Each part is small enough for the filter, but not all of them together (research.md, R10, "Limits against overload"). */
export const overloads: Readonly<Record<string, (recipient: string, text: string) => string>> = {
  "six parts with many signs in other readings": (recipient, text) =>
    htmlMail(recipient, Array.from({ length: 6 }, () => htmlPart(`<p>${text}</p>${fourNames}`, signLine, 1_800_000))),
  "a large text with many links in other readings": (recipient, text) =>
    htmlMail(recipient, [htmlPart(`<p>${text}</p>${fourNames}`, `${"www.a ".repeat(130)}\r\n`, 25_800_000)]),
  "a large text with many names of domains in two readings": (recipient, text) =>
    htmlMail(recipient, [`Content-Type: text/plain; charset=utf-7\r\n\r\n${text}\r\n+ADo-\r\n${`${"a.co\t".repeat(190)}\r\n`.repeat(26_000)}`]),
  "a large text that grows in other readings": (recipient, text) => {
    const twoWideNames = "<meta charset=utf-16be><meta charset=utf-16le><p>\u0000xy\u0000</p>\r\n";
    return htmlMail(recipient, [htmlPart(`<p>${text}</p>${twoWideNames}`, signLine, 25_800_000)]);
  },
};

/** The clean message that needs the most memory (research.md, R22): both numbers are just under the limits. */
export function mostReadings(recipient: string): string {
  return htmlMail(recipient, [
    htmlPart("<meta charset=ibm037><p>", signLine, 24_100_000),
    htmlPart(fourNames, signLine, 385_000),
  ]);
}
