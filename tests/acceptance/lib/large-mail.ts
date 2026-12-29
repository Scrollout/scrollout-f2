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

/** "The meeting starts at ten." in windows-874, with one byte for each Thai letter. In UTF-8, each one has three bytes. */
const thaiLine = `${"ประชุมเริ่มเวลาสิบโมง".replaceAll(/./gu, (letter) => String.fromCodePoint((letter.codePointAt(0) ?? 0) - 0x0e00 + 0xa0))}\r\n`;

/** Large messages with a text at their end. */
export const largeForms: Readonly<Record<string, (recipient: string, text: string) => string>> = {
  "a Thai HTML text of 25 MiB": (recipient, text) =>
    filled(`${headers(recipient, "text/html; charset=windows-874")}Content-Transfer-Encoding: 8bit\r\n\r\n`, thaiLine, `<p>${text}</p>`),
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
