/**
 * Forms that hide a text from the filter, but not from a mail program (research.md, R10).
 * Each form is one line: its name, and the part of a message with this text.
 */
import { randomUUID } from "node:crypto";
import { base64, calendar, cleanLine, cleanText, mixed, oneBoundary, twoBoundaries, type PartWith } from "./mime.ts";

type Forms = Readonly<Record<string, PartWith>>;

const plain = "Content-Type: text/plain; charset";
const html = "Content-Type: text/html; charset";

/** The text with this in its middle. The place is in GTUBE, and in the name of a link target. */
function split(text: string, inside: string): string {
  const place = text.includes("://") ? text.indexOf("://") + 10 : 10;
  return `${text.slice(0, place)}${inside}${text.slice(place)}`;
}

/** Each special character of the text in the form of UTF-7 (RFC 2152). */
export function utf7(text: string): string {
  return text.replaceAll(/[*:@]/gu, (character) => `+${Buffer.from(`\0${character}`, "latin1").toString("base64").replaceAll("=", "")}-`);
}

const formatFlowed = "Content-Type: text/plain; charset=us-ascii; format=flowed";

/** A mail program joins the lines, and removes the space at their end (RFC 3676, section 4.2). */
const flowed = `${formatFlowed}; delsp=yes`;

/** Postfix breaks a line after this number of bytes, and starts the next one with a space. Then come 997 bytes for each line. */
const lineLimit = 998;

/** A header whose value breaks at the delivery after `start`. */
function longHeader(start: string, end: string): string {
  const type = 'Content-Type: multipart/mixed; x="';
  return `${type}${"a".repeat(lineLimit - type.length - start.length)}${start}${end}`;
}

/** A line of the text that starts a part after the delivery. The part is in Base64, so no rule finds it in the text. */
function longLine(before: number): PartWith {
  return (text) => `${mixed}=c1\r\n\r\n--c1\r\n${cleanText}${"a".repeat(before)}--c1\r\nContent-Type: text/plain\r\n${base64(text)}\r\n--c1--`;
}

/** The mail program removes the space at the end of the line, and then the one that Postfix adds. */
function joinedAfterDelivery(header: string): PartWith {
  return (text) => {
    const first = split(text, " \n").split("\n")[0] ?? "";
    return `${header}\r\n\r\n${"a".repeat(lineLimit - first.length - 1)} ${split(text, " ")}`;
  };
}

/** T199: Postfix breaks a line of more than 998 bytes, after the filter has read it. */
const longLines: Forms = {
  "a boundary that breaks at the delivery": twoBoundaries(longHeader('"; boundary="c1', 'c2"'), ["c1c2", "c1 c2"]),
  "a boundary without quotes that breaks at the delivery": twoBoundaries(longHeader('"; boundary=c1', "c2"), ["c1c2", "c1"]),
  "the line of a boundary after 998 bytes": longLine(lineLimit),
  "the line of a boundary after 1,995 bytes": longLine(lineLimit + 997),
  "a text whose lines are joined after the delivery": joinedAfterDelivery(flowed),
  // T223: only the value "no" means that no line is joined.
  ...Object.fromEntries(['DelSp="YES"', "delsp=no; delsp=yes", "delsp=no (; delsp=yes)", "delsp*0=y; delsp*1=es"].map((value) =>
    [`a text whose lines are joined after the delivery, with ${value}`, joinedAfterDelivery(`${formatFlowed}; ${value}`)])),
};

/** Character sets that change ASCII letters. A mail program that does not know the name shows the letters. */
const wrongNames = ["ibm037", "cp037", "ibm-500", "ibm-930", "utf-32", "unicode", "bocu-1", "scsu", "utf-16be"];

/** T200: the name of the character set hides the text. */
const characterSets: Forms = {
  ...Object.fromEntries(wrongNames.flatMap((name): [string, PartWith][] => [
    [`a text with the wrong name ${name}`, (text) => `${plain}=${name}\r\n\r\n${text}`],
    [`HTML with the wrong name ${name}`, (text) => `${html}=${name}\r\n\r\n<p>${text}</p>`],
    [`HTML with an entity, with the wrong name ${name}`, (text) => `${html}=${name}\r\n\r\n<p>${text.replaceAll("4", "&#52;")}</p>`],
  ])),
  "iso-2022-jp with empty escape codes": (text) => `${plain}=iso-2022-jp\r\n\r\n${split(text, "\u001B$B\u001B(B")}`,
  "iso-2022-jp with a needless escape code": (text) => `${plain}=iso-2022-jp\r\n\r\n${split(text, "\u001B(B")}`,
  "hz-gb-2312 with empty escape codes": (text) => `${plain}=hz-gb-2312\r\n\r\n${split(text, "~{~}")}`,
  "HTML in iso-2022-jp with empty escape codes": (text) => `${html}=iso-2022-jp\r\n\r\n<p>${split(text, "\u001B$B\u001B(B")}</p>`,
  "HTML that names utf-7 itself": (text) => `Content-Type: text/html\r\n\r\n<html><head><meta charset="utf-7"></head><p>${utf7(text)}</p></html>`,
  "HTML that names utf-7 in the old form": (text) => `Content-Type: text/html\r\n\r\n<meta http-equiv="Content-Type" content="text/html; charset=utf-7"><p>${utf7(text)}</p>`,
  "HTML that names utf-7 after four other character sets": (text) =>
    `Content-Type: text/html\r\n\r\n${["utf-32", "utf-16be", "bocu-1", "scsu", "utf-7"].map((name) => `<meta charset="${name}">`).join("")}<p>${utf7(text)}</p>`,
  "a calendar in utf-7": (text) => `Content-Type: text/calendar; charset=utf-7\r\n\r\n${calendar(`DESCRIPTION:${utf7(text)}`)}`,
  "a calendar in iso-2022-jp": (text) => `Content-Type: text/calendar; charset=iso-2022-jp\r\n\r\n${calendar(`DESCRIPTION:${split(text, "\u001B(B")}`)}`,
  "a contact file in utf-7": (text) => `Content-Type: text/vcard; charset=utf-7\r\n\r\nBEGIN:VCARD\r\nVERSION:3.0\r\nNOTE:${utf7(text)}\r\nEND:VCARD`,
  "csv in utf-7": (text) => `Content-Type: text/csv; charset=utf-7\r\n\r\na,b,c\r\n1,2,3\r\n4,${utf7(text)},6`,
  "xml in utf-7": (text) => `Content-Type: text/xml; charset=utf-7\r\n\r\n<?xml version="1.0"?>\r\n<Invoice><Note>${utf7(text)}</Note></Invoice>`,
  "xml that names utf-7 itself": (text) => `Content-Type: text/xml\r\n\r\n<?xml version="1.0" encoding="utf-7"?>\r\n<Invoice><Note>${utf7(text)}</Note></Invoice>`,
};

/** A part after a line that only some mail programs take for the line of a boundary. The filter sees a file. */
function afterLine(line: string): PartWith {
  return (text) => `${mixed}=c1\r\n\r\n--c1\r\n${cleanText}${line}\r\nContent-Type: text/plain\r\n${base64(text)}\r\n--c1--`;
}

/** Some mail programs end a header line at a single CR, and then find a text in this file. Postfix puts a space in its place. */
export function singleCrInHeader(text: string): string {
  return `X-Note: a\rContent-Type: text/plain\r\nContent-Type: application/octet-stream\r\n${base64(text)}`;
}

/** T201: mail programs find different parts. */
const boundaries: Forms = {
  "a boundary on two lines, with a tab": twoBoundaries(`${mixed}="c1\r\n\tc2"`, ["c1 c2", "c1\tc2"]),
  "a boundary on two lines, with two spaces": twoBoundaries(`${mixed}="c1\r\n  c2"`, ["c1 c2", "c1  c2"]),
  "a boundary on two lines, without the space": twoBoundaries(`${mixed}="c1\r\n c2"`, ["c1 c2", "c1c2"]),
  "a second boundary with an unknown sign after its name": twoBoundaries("Content-Type: multipart/mixed; boundary*x=c2; boundary=c1"),
  "a second boundary with a sign after its number": twoBoundaries("Content-Type: multipart/mixed; boundary*0x=c2; boundary=c1"),
  "a second character set with an unknown sign after its name": (text) => `${plain}=us-ascii; charset*x=utf-16le\r\n${base64(Buffer.from(text, "utf16le").toString("latin1"))}`,
  "a space before the line of the boundary": afterLine(" --c1"),
  "a tab and spaces before the line of the boundary": afterLine("\t  --c1"),
};

/** T202: see `flowed`. */
const joinedLines: Forms = {
  "a text whose lines are joined": (text) => `${flowed}\r\n\r\n${split(text, " \r\n")}`,
  "a cited text whose lines are joined": (text) => `${flowed}\r\n\r\n> ${split(text, " \r\n> ")}`,
  "a text with joined lines in another order of the parameters": (text) => `Content-Type: text/plain; DelSp="yes"; Format=Flowed\r\n\r\n${split(text, " \r\n")}`,
};

/** One text with 8-bit letters. Postfix converts it for a next hop that does not offer 8BITMIME. */
const eightBit = "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\nThe caf\u00C3\u00A9 opens at ten.\r\n";

/** A line in 8 bits before the text. After the conversion, the line starts a part. */
function eightBitPart(boundary: string, line: string, next: PartWith, later = ""): PartWith {
  return (text) => `${mixed}="${boundary}"\r\n\r\n--${boundary}\r\n${eightBit}${line}\r\n${next(text)}\r\n${later}--${boundary}--`;
}

/** Postfix takes this line for a header and does not convert it. A mail program then decodes the text, because it sees no new part. */
const quotedLine: PartWith = (text) => `X-Note: ${text.replaceAll(/^.|[*:@]/gu, (character) => `=${(character.codePointAt(0) ?? 0).toString(16).toUpperCase()}`)}`;

const base64Text: PartWith = (text) => `Content-Type: text/plain\r\n${base64(text.padEnd(Math.ceil(text.length / 3) * 3))}`;

/** T211: at the delivery, Postfix finds or makes the line of a boundary in a text of 8 bits. */
const conversion: Forms = {
  "other text after the boundary": eightBitPart("c1", "--c1x", quotedLine),
  "other text after the last boundary": eightBitPart("c1", "--c1--x", quotedLine),
  "the boundary of a later part, which starts with the boundary around it":
    eightBitPart("c1", "--c1x", quotedLine, `--c1\r\n${mixed}=c1x\r\n\r\n--c1x\r\n${cleanText}--c1x--\r\n`),
  "an equals sign that becomes a boundary": eightBitPart("c=3D1", "--c=1", base64Text),
  "a letter of 8 bits that becomes a boundary": eightBitPart("c=E91", "--c\u00E91", base64Text),
  "a control character that becomes a boundary": eightBitPart("c=071", "--c\u00071", base64Text),
  "a space at the end of a line that becomes a boundary": eightBitPart("c=20", "--c ", base64Text),
  "an equals sign after a long line that becomes a boundary": eightBitPart("c=3D1", `${"a".repeat(73)}--c=1`, base64Text),
};

/** T212: some mail programs read on after the "=" of Base64. */
const base64AfterEnd: Forms = {
  "Base64 with one = between two pieces": (text) => {
    // These 34 bytes give Base64 that ends with "==".
    const firstPiece = Buffer.from("Notes for the meeting of today.".padEnd(34)).toString("base64");
    return `Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n${firstPiece.slice(0, -1)}\r\n${Buffer.from(text).toString("base64")}`;
  },
  "Base64 with = in its middle": (text) => {
    const content = Buffer.from(`Notes for the meeting of today, see below. ${text}`).toString("base64");
    return `Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n${content.slice(0, 43)}=${content.slice(43)}`;
  },
};

/** Rspamd reads no text of such a part, but a mail program can show it (RFC 2045, section 5.2). */
export const typesNotRead = ["foo", "plain", '"text/plain"', "multipart/mixed", "multipart/mixed; boundary=zz"] as const;

export const hiddenForms = { longLines, characterSets, boundaries, joinedLines, conversion, base64AfterEnd } as const;

/** Clean mail that is like the forms above. The filter must not reject it. */
export const similarForms: Readonly<Record<string, string>> = {
  "a boundary on its own line": `Content-Type: multipart/mixed;\r\n\tboundary="c1"\r\n\r\n--c1\r\n${cleanText}--c1--`,
  "a boundary of 40 characters in the form of RFC 2231": oneBoundary(`boundary*=us-ascii'en'${"%61".repeat(40)}`, "a".repeat(40))(cleanLine),
  "a boundary of 70 characters with its character set": oneBoundary(`boundary*=us-ascii'en'${"a".repeat(70)}`, "a".repeat(70))(cleanLine),
  "spaces and tabs after each boundary": `${mixed}=c1\r\n\r\n--c1 \t \r\n${cleanText}--c1-- \t `,
  "a boundary with an equals sign and two digits": `${mixed}="==20==_c=3D1"\r\n\r\n--==20==_c=3D1\r\n${eightBit}--c=1\r\n--==20==_c=3D1--`,
  "Base64 with one = and empty lines after it": `Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n${Buffer.from(cleanLine.padEnd(35)).toString("base64")}\r\n\r\n\r\n`,
  "Base64 with two = and empty lines after it": `Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n${Buffer.from(cleanLine.padEnd(34)).toString("base64")}\r\n\r\n\r\n`,
  "a text with joined lines": `${flowed}\r\n\r\n${split(cleanLine, " \r\n")}`,
  "a text with joined lines of 998 bytes": `${flowed}\r\n\r\n${"a".repeat(lineLimit - 1)} \r\n${cleanLine}`,
  ...Object.fromEntries(["delsp=no", 'DelSp="No"'].flatMap((value) => [
    [`a text with a long line and ${value}`, `${formatFlowed}; ${value}\r\n\r\n${`${cleanLine} `.repeat(100)}`],
    [`a text with short lines and ${value}`, `${formatFlowed}; ${value}\r\n\r\n${cleanText}`],
  ])),
  "HTML that names four other character sets": `Content-Type: text/html\r\n\r\n${["utf-32", "utf-16be", "bocu-1", "utf-7"].map((name) => `<meta charset="${name}">`).join("")}<p>${cleanLine}</p>`,
  "a text with a long line": `${plain}=utf-8\r\n\r\n${`${cleanLine} `.repeat(100)}`,
  "a text with lines that start with a space and two hyphens": `${mixed}=c1\r\n\r\n--c1\r\n${cleanText} -- \r\n  --option\r\n --c0\r\n--c1--`,
  "iso-2022-jp": `${plain}=iso-2022-jp\r\n\r\n\u001B$B$3$s$K$A$O\u001B(B, ${cleanLine}`,
};

const received = (from: string, by: string): string => `Received: from ${from} (${from} [192.0.2.7]) by ${by} with ESMTPS; Tue, 29 Dec 2026 11:59:00 +0000`;

/**
 * One rule gives 5 points because `Reply-To` is the recipient, and these are the limit of level 1. The form of the mail then takes 0.1 away.
 * By default, Rspamd starts no other rule after the limit.
 */
export function afterManyPoints(text: string): string {
  return [
    received("b.outside.example", "a.outside.example"), received("c.outside.example", "b.outside.example"),
    "From: A <a@outside.example>", "To: List <list@outside-list.example>", "Reply-To: list@outside-list.example",
    "Subject: notes", `Message-ID: <${randomUUID()}@outside.example>`, `Date: ${new Date().toUTCString().replace("GMT", "+0000")}`, "MIME-Version: 1.0",
    "Content-Type: multipart/alternative; boundary=b", "",
    `--b\r\n${cleanText}--b\r\nContent-Type: text/plain\r\n${base64(text)}\r\n--b--`, "",
  ].join("\r\n");
}
