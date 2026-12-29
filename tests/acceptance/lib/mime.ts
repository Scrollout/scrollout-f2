import { randomInt, randomUUID } from "node:crypto";

/** The line of GTUBE. It has 68 bytes. */
export const gtubeLine = "XJS*C4JDBQADN1.NSBN3*2IDNEN*GTUBE-STANDARD-ANTI-UBE-TEST-EMAIL*C.34X";

/** One line of a clean text. */
export const cleanLine = "Hello, the meeting starts at ten.";

export const cleanText = `Content-Type: text/plain; charset=utf-8\r\n\r\n${cleanLine}\r\n`;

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

/** A message whose only content is this part. The part has its own header. */
export function partAlone(recipient: string, part: string): string {
  return `${headers(recipient)}${part}\r\n`;
}

/** A clean text, and then these parts. */
export function partAfterText(recipient: string, ...parts: readonly string[]): string {
  return multipart(recipient, [cleanText, ...parts.map((part) => `${part}\r\n`)]);
}

export type PartWith = (text: string) => string;

export function base64(content: string): string {
  return `Content-Transfer-Encoding: base64\r\n\r\n${Buffer.from(content, "latin1").toString("base64").replaceAll(/.{76}/gu, "$&\r\n")}`;
}

/** Rspamd takes these six bytes for the start of a ZIP file. */
const zipStart = "PK\u0003\u0004\u0014\u0000";

export function calendar(line: string): string {
  return `BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\n${line}\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n`;
}

/** Text that Rspamd drops, but a mail program can show. */
export const hiddenText: Record<string, PartWith> = {
  "a forwarded mail without a header": (text) => `Content-Type: message/rfc822\r\n\r\n${text}\r\n\r\nMore text.`,
  "a forwarded mail with lines after \"From\"": (text) => `Content-Type: message/rfc822\r\n\r\nFrom now on:\r\nFrom ${text}\r\n\r\nMore text.`,
  "a forwarded mail that starts with a space": (text) => `Content-Type: message/rfc822\r\n\r\n \r\nNote: ${text}\r\n\r\nMore text.`,
  "HTML that starts like a docx": (text) => `Content-Type: text/html\r\nContent-Disposition: inline; filename="a.docx"\r\n${base64(`${zipStart}${text}`)}`,
  "a text that starts like a ZIP file": (text) => `Content-Type: text/plain\r\nContent-Disposition: inline; filename="a.pdf"\r\n${base64(`${zipStart}${text}`)}`,
  // Without a colon, Rspamd reads the part as text.
  "a calendar without its first line": (text) => `Content-Type: text/calendar\r\n\r\nNOTE:${text}`,
  "a contact file without its first line": (text) => `Content-Type: text/vcard\r\n\r\nNOTE:${text}`,
};

/** In a message with one part, Postfix adds the blank line. So this is only for a later part. */
export const withoutBlankLine: PartWith = (text) => `Content-Type: text/plain\r\n${text}\r\n\r\nMore text.`;

/** Without a blank line after the text, Rspamd reads the text. */
export const onlyTextInMail: PartWith = (text) => `Content-Type: message/rfc822\r\n\r\n${text}`;

/** Each character as two bytes. */
export function utf16(text: string): string {
  return Buffer.from(text, "utf16le").toString("latin1");
}

/** Mail programs ignore NUL characters, e.g. Chromium in HTML. */
const nul = {
  "one NUL character": (text: string): string => `${text.slice(0, 10)}\u0000${text.slice(10)}`,
  "a NUL character in each word": (text: string): string => text.replaceAll(/.{4}/gu, "$&\u0000"),
} as const;

const textWithNul: Record<string, PartWith> = Object.fromEntries(Object.entries(nul).flatMap(([name, add]) => [
  [`a text with ${name}`, (text: string): string => `Content-Type: text/plain; charset=utf-8\r\n${base64(add(text))}`],
  [`HTML with ${name}`, (text: string): string => `Content-Type: text/html; charset=utf-8\r\n${base64(`<p>${add(text)}</p>`)}`],
]));

/** Text that Rspamd skips. The filter reads it with its own rule. */
export const skippedText: Record<string, PartWith> = {
  ...textWithNul,
  "a text in UTF-16": (text) => `Content-Type: text/plain; charset=utf-16le\r\n${base64(utf16(text))}`,
  "a forwarded mail that starts with a blank line": (text) => `Content-Type: message/rfc822\r\n\r\n\r\nNote: ${text}\r\n\r\nMore text.`,
  "a calendar": (text) => `Content-Type: text/calendar; method=REQUEST\r\n\r\n${calendar(`DESCRIPTION:${text}`)}`,
  "a calendar with a long line": (text) => `Content-Type: text/calendar\r\n\r\n${calendar(`DESCRIPTION:${text.slice(0, 20)}\r\n ${text.slice(20)}`)}`,
  "text after the first line of a calendar": (text) => `Content-Type: text/calendar\r\n\r\nBEGIN:VCALENDAR\r\nPlease read:\r\n${text}`,
  "a contact file": (text) => `Content-Type: text/vcard\r\n\r\nBEGIN:VCARD\r\nVERSION:3.0\r\nNOTE:${text}\r\nEND:VCARD`,
  "csv": (text) => `Content-Type: text/csv\r\n\r\na,b,c\r\n1,2,3\r\n4,${text},6`,
  "xml": (text) => `Content-Type: text/xml\r\n\r\n<?xml version="1.0" encoding="UTF-8"?>\r\n<Invoice><Note>${text}</Note></Invoice>`,
};

export const mixed = "Content-Type: multipart/mixed; boundary";

/**
 * Two boundaries: one has a clean text, the other one this text. Each mail program shows only one of them.
 * `b` must not be the start of them: it is the boundary of the message around this part.
 */
export function twoBoundaries(header: string, [shown, hidden] = ["c1", "c2"]): PartWith {
  return (text) => `${header}\r\n\r\n--${shown}\r\n${cleanText}--${shown}--\r\n--${hidden}\r\nContent-Type: text/plain\r\n\r\n${text}\r\n--${hidden}--`;
}

/** A mail program without a boundary shows all lines as text. Rspamd reads only the part after the text, if it finds one. */
function falsePart(header: string): PartWith {
  return (text) => `${header}\r\n\r\n${text}\r\n--c1\r\n${cleanText}--c1--`;
}

/** A mail program that does not know the encoding shows the text as it is. */
function notEncoded(encoding: string): PartWith {
  return (text) => `Content-Type: text/plain\r\nContent-Transfer-Encoding: ${encoding}\r\n\r\n${text}`;
}

/** The text is readable only in UTF-16. */
function inUtf16(parameters: string): PartWith {
  return (text) => `Content-Type: text/plain; ${parameters}\r\n${base64(utf16(text))}`;
}

/** The text has several lines in Base64. In one line, Rspamd finds the encoding without the header. */
function encoded(header: string): PartWith {
  return (text) => `Content-Type: text/plain\r\n${header}\r\n\r\n${Buffer.from(text).toString("base64").replaceAll(/.{40}/gu, "$&\r\n")}`;
}

/** Headers that mail programs can read in different ways (research.md, R10, "Valid headers of a part"). */
export const wrongHeaders: Record<string, PartWith> = {
  "a boundary with a tab": twoBoundaries(`${mixed}="c\t2"`, ["c 2", "c\t2"]),
  "a boundary with a tab at its end": twoBoundaries(`${mixed}="c2\t"`, ["c2\t", "c2"]),
  "a boundary with a backslash": twoBoundaries(`${mixed}="c\\1"`, ["c1", "c\\1"]),
  "a boundary with a backslash, the other way around": twoBoundaries(`${mixed}="c\\1"`, ["c\\1", "c1"]),
  "a boundary with a backslash in pieces": twoBoundaries(`${mixed}*0="c"; boundary*1="\\1"`, ["c1", "c\\1"]),
  "an encoded word as the boundary": twoBoundaries(`${mixed}="=?us-ascii?q?c2?="`, ["c2", "=?us-ascii?q?c2?="]),
  "an encoded word as the boundary, the other way around": twoBoundaries(`${mixed}="=?us-ascii?q?c2?="`, ["=?us-ascii?q?c2?=", "c2"]),
  "a boundary with an equals sign, without quotes": twoBoundaries(`${mixed}=c=2`, ["c=2", "c"]),
  "a boundary without its end quote": twoBoundaries(`${mixed}="c2; x=y`, ["c2; x=y", "c2"]),
  "a boundary with a space at its end": twoBoundaries(`${mixed}="c2 "`, ["c2 ", "c2"]),
  "a boundary with 71 characters": twoBoundaries(`${mixed}=${"c".repeat(71)}`, ["c".repeat(71), "c".repeat(70)]),
  "no boundary": falsePart("Content-Type: multipart/mixed"),
  "an empty boundary": falsePart(`${mixed}=""`),
  "an encoding with a comment": notEncoded("base64 (c)"),
  "an encoding after a comment": notEncoded("(c) base64"),
  "quoted-printable with a comment": notEncoded("quoted-printable (c)"),
  "an encoding with a semicolon": notEncoded("base64;"),
  "a wrong name of an encoding": notEncoded("base-64"),
  "an unknown encoding": notEncoded("utf-8"),
  "a comment, and a text in Base64": encoded("Content-Transfer-Encoding: base64 (c)"),
  "a character set, and one in pieces": inUtf16("charset=us-ascii; charset*0=utf-16le"),
  "a character set, and one with a language": inUtf16("charset=us-ascii; charset*=''utf-16le"),
  "two character sets": inUtf16("charset=us-ascii; charset=utf-16le"),
  "a character set without its end quote": inUtf16('charset="utf-16le'),
  "a character set with a colon": inUtf16("charset=utf-16le:x"),
  "a boundary, and one in pieces": twoBoundaries(`${mixed}=c1; boundary*0=c; boundary*1=2`),
  "a boundary, and one with its character set": twoBoundaries(`${mixed}=c1; boundary*=us-ascii''c%32`),
  "two boundaries": twoBoundaries(`${mixed}=c1; boundary=c2`),
  "two boundaries in quotes and in two lines": twoBoundaries(`${mixed}="c1";\r\n\tBoundary="c2"`),
  "a boundary, and one in a comment": twoBoundaries(`${mixed}=c1 (; boundary=c2)`),
  "a piece of a boundary twice": twoBoundaries(`${mixed}*0=c; boundary*1=1; boundary*1=2`),
  "two types, both with parts": twoBoundaries(`${mixed}=c2\r\n${mixed}=c1`),
  "two types, text and parts": (text) => `Content-Type: text/plain\r\n${mixed}=c1\r\n\r\n${text}\r\n--c1\r\n${cleanText}--c1--`,
  "an encoding with a second word": encoded("Content-Transfer-Encoding: base64 foo"),
  "an encoding in quotes": encoded('Content-Transfer-Encoding: "base64"'),
  "two encodings": encoded("Content-Transfer-Encoding: 7bit\r\nContent-Transfer-Encoding: base64"),
};

/** `b` must not be the start of the boundary, see twoBoundaries: the filter refuses such a message (RFC 2046, section 5.1.1). */
export function oneBoundary(parameters: string, boundary = "c2"): PartWith {
  return (text) => `Content-Type: multipart/mixed; ${parameters}\r\n\r\n--${boundary}\r\nContent-Type: text/plain\r\n\r\n${text}\r\n--${boundary}--`;
}

/** RFC 2045, section 6.1. The text of a test has no character that "quoted-printable" changes, except "=". */
const encodings: Record<string, PartWith> = {
  "7bit": (text) => text,
  "8bit": (text) => text,
  "binary": (text) => text,
  "quoted-printable": (text) => text.replaceAll("=", "=3D"),
  "base64": (text) => Buffer.from(text).toString("base64").replaceAll(/.{40}/gu, "$&\r\n"),
};

/** Unusual headers with only one meaning. */
export const clearHeaders: Record<string, PartWith> = {
  "a boundary in pieces": oneBoundary("boundary*0=c; boundary*1=2"),
  "a boundary in pieces, the last one first": oneBoundary("boundary*1=2; boundary*0*=us-ascii''c"),
  "a boundary with its character set": oneBoundary("boundary*=us-ascii''c%32"),
  "a boundary with its own name in it": oneBoundary('boundary="==boundary=="; type="text/html"', "==boundary=="),
  "a boundary with 70 characters": oneBoundary(`boundary=${"c".repeat(70)}`, "c".repeat(70)),
  "a boundary with each special character": oneBoundary('boundary="c \'()+_,-./:=?2"', "c '()+_,-./:=?2"),
  ...Object.fromEntries(Object.entries(encodings).flatMap(([name, encode]) =>
    // Only these three do not change the text.
    [name, name.toUpperCase(), `${name} `, ...(["7bit", "8bit", "binary"].includes(name) ? [`${name} (a comment)`, `(a comment) ${name}`] : [])].map((value): [string, PartWith] =>
      [`the encoding "${value}"`, (text) => `Content-Type: text/plain\r\nContent-Transfer-Encoding: ${value}\r\n\r\n${encode(text)}`]))),
};

/** Two times the same value is no contradiction. */
export const sameHeaderTwice: Record<string, PartWith> = {
  "the same type twice": oneBoundary(`boundary=c2\r\n${mixed}=c2`),
  "the same encoding twice": encoded("Content-Transfer-Encoding: base64\r\nContent-Transfer-Encoding: Base64"),
};

function attachment(type: string, name: string, content: string): string {
  return `Content-Type: ${type}\r\nContent-Disposition: attachment; filename="${name}"\r\n${content}`;
}

/** A ZIP file with the two parts that each docx has. */
const docx =
  "UEsDBBQAAAAAAAAAIQDHHBc8CAAAAAgAAAATAAAAW0NvbnRlbnRfVHlwZXNdLnhtbDxUeXBlcy8+" +
  "UEsDBBQAAAAAAAAAIQAWw3oZBAAAAAQAAAARAAAAd29yZC9kb2N1bWVudC54bWw8dy8+UEsBAhQD" +
  "FAAAAAAAAAAhAMccFzwIAAAACAAAABMAAAAAAAAAAAAAAIABAAAAAFtDb250ZW50X1R5cGVzXS54" +
  "bWxQSwECFAMUAAAAAAAAACEAFsN6GQQAAAAEAAAAEQAAAAAAAAAAAAAAgAE5AAAAd29yZC9kb2N1" +
  "bWVudC54bWxQSwUGAAAAAAIAAgCAAAAAbAAAAAAA";

const innerHeader = [
  "Return-Path: <a@outside.example>",
  "Received: from a.example (a.example [192.0.2.1])",
  "\tby b.example with ESMTP id 1;",
  "\tMon, 28 Dec 2026 10:00:00 +0000",
  "From: A <a@outside.example>",
  "Subject: a long subject",
  " that goes on",
  "X-Empty:",
  "",
].join("\r\n");

const innerMail = `${innerHeader}\r\n${cleanLine}`;

/** Parts of normal mail that are like the ones above. */
export const normalParts: Record<string, readonly string[]> = {
  "an invitation": [`Content-Type: text/calendar; method=REQUEST; charset=utf-8\r\n${base64(calendar("SUMMARY:Weekly meeting"))}`],
  "a bounce": [
    "Content-Type: message/delivery-status\r\n\r\nReporting-MTA: dns; b.example\r\n\r\nFinal-Recipient: rfc822; c@b.example\r\nAction: failed\r\nStatus: 5.1.1\r\n",
    `Content-Type: message/rfc822\r\n\r\n${innerMail}`,
  ],
  "a bounce with only the header": [`Content-Type: message/rfc822\r\n\r\n${innerHeader}`],
  "a bounce with only the header of a multipart": [`Content-Type: message/rfc822\r\n\r\n${innerHeader}Content-Type: multipart/alternative; boundary="x"\r\n\r\n`],
  "a forwarded mail": [`Content-Type: message/rfc822\r\n\r\n${innerMail}`],
  "a forwarded mail from a mail file": [`Content-Type: message/rfc822\r\n\r\nFrom a@outside.example Mon Dec 28 10:00:00 2026\r\n${innerMail}`],
  "docx": [attachment("application/vnd.openxmlformats-officedocument.wordprocessingml.document", "a.docx", `Content-Transfer-Encoding: base64\r\n\r\n${docx}`)],
  "csv and txt": [attachment("text/csv", "a.csv", "\r\na,b,c\r\n1,2,3"), attachment("text/plain", "a.txt", `\r\n${cleanLine}`)],
  "an invoice as xml": [attachment("text/xml", "invoice.xml", base64('<?xml version="1.0" encoding="UTF-8"?>\r\n<Invoice><ID>1</ID></Invoice>'))],
  "a contact file": [attachment("text/vcard", "a.vcf", "\r\nBEGIN:VCARD\r\nVERSION:3.0\r\nFN:A\r\nEND:VCARD")],
};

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
