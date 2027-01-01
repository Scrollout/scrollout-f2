/** Own messages for what the public collections lack: bounces, invitations, signed mail, mail of shops and companies, and many languages. */
import { readFileSync } from "node:fs";
import { manySigns, mostReadings } from "../lib/large-mail.ts";
import { similarForms } from "../lib/hidden-text.ts";
import { base64, calendar, cleanLine, clearHeaders, normalParts, partAfterText, partAlone, sameHeaderTwice } from "../lib/mime.ts";
import type { Message } from "./mail-path.ts";
import { languageParts } from "./languages.ts";

const text = (content: string, type = "plain; charset=utf-8"): string => `Content-Type: text/${type}\r\n\r\n${content}`;

function multipart(type: string, boundary: string, parts: readonly string[]): string {
  return `Content-Type: multipart/${type};\r\n\tboundary="${boundary}"\r\n\r\n${parts.map((part) => `--${boundary}\r\n${part}\r\n`).join("")}--${boundary}--`;
}

const original = [
  "Received: from mail.example (mail.example [192.0.2.1]) by mx.example; Mon, 28 Dec 2026 10:00:00 +0000",
  "From: A <a@outside.example>",
  "To: B <b@b.example>",
  "Subject: notes",
  "Message-ID: <1@outside.example>",
].join("\r\n");
const originalMultipart = `${original}\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary="inner"`;

function bounces(): Readonly<Record<string, string>> {
  const status = "Content-Type: message/delivery-status\r\n\r\nReporting-MTA: dns; b.example\r\n\r\nFinal-Recipient: rfc822; c@b.example\r\nAction: failed\r\nStatus: 5.1.1\r\n";
  const failed = text("Your message could not be delivered to c@b.example.");
  return {
    "a bounce with the complete message": multipart("report; report-type=delivery-status", "D1.1/mail.b.example", [failed, status, `Content-Type: message/rfc822\r\n\r\n${original}\r\n\r\n${cleanLine}`]),
    "a bounce with the header in its own type": multipart("report; report-type=delivery-status", "D2", [failed, status, `Content-Type: text/rfc822-headers\r\n\r\n${original}`]),
    "a bounce with the header of a multipart in its own type": multipart("report; report-type=delivery-status", "D3", [failed, status, `Content-Type: text/rfc822-headers\r\n\r\n${originalMultipart}`]),
    "a bounce with the header of a multipart": multipart("report; report-type=delivery-status", "D4", [failed, status, `Content-Type: message/rfc822\r\n\r\n${originalMultipart}\r\n\r\n`]),
    "a bounce with the message as plain text": text(`This is the mail system. I could not deliver your message.\r\n\r\n--- Below this line is a copy of the message.\r\n\r\n${originalMultipart}\r\n\r\n--inner\r\nContent-Type: text/plain\r\n\r\n${cleanLine}\r\n--inner--`),
    "a confirmation of reading": multipart("report; report-type=disposition-notification", "D5", [text("Your message was displayed."), "Content-Type: message/disposition-notification\r\n\r\nReporting-UA: mail.example\r\nFinal-Recipient: rfc822;b@b.example\r\nDisposition: manual-action/MDN-sent-manually; displayed\r\n"]),
    "a report of abuse": multipart("report; report-type=feedback-report", "D6", [text("This is a report."), "Content-Type: message/feedback-report\r\n\r\nFeedback-Type: abuse\r\nUser-Agent: Report/1.0\r\nVersion: 1\r\n", `Content-Type: message/rfc822\r\nContent-Disposition: inline\r\n\r\n${original}\r\n\r\n${cleanLine}`]),
  };
}

function invitations(): Readonly<Record<string, string>> {
  const event = calendar([
    "UID:1@outside.example", "DTSTAMP:20261228T100000Z", "DTSTART:20261229T100000Z", "DTEND:20261229T110000Z",
    "ORGANIZER;CN=A:mailto:a@outside.example", "ATTENDEE;CN=B;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:b@b.example",
    "SUMMARY:Weekly meeting", "LOCATION:Room 4",
    "DESCRIPTION:Hello\\, please bring your notes.\\nJoin the meeting: https://meet.exampl\r\n e.org/room/4?id=1\\n\\nThe agenda is in the folder of the project\\;\r\n  each person has five minutes.",
  ].join("\r\n"));
  const page = `<html><head><meta http-equiv="Content-Type" content="text/html; charset=utf-8"></head><body><p>${cleanLine}</p></body></html>`;
  return {
    "an invitation with three forms of the text": multipart("alternative", "_000_AM0PR01MB1234_", [text(cleanLine), text(page, "html; charset=\"utf-8\""), `Content-Type: text/calendar; charset="utf-8"; method=REQUEST\r\n${base64(event)}`]),
    "an invitation with a file": multipart("mixed", "000000000000a1b2c3", [
      multipart("alternative", "000000000000a1b2c2", [`Content-Type: text/plain; charset="UTF-8"; format=flowed; delsp=yes\r\n\r\nHello, the meeting \r\nstarts at ten.\r\n\r\nhttps://meet.example.org/room/4?id=1&place= \r\nroom-4`, text(page, "html; charset=\"UTF-8\""), `Content-Type: text/calendar; charset="UTF-8"; method=REQUEST\r\nContent-Transfer-Encoding: 7bit\r\n\r\n${event}`]),
      `Content-Type: application/ics; name="invite.ics"\r\nContent-Disposition: attachment; filename="invite.ics"\r\n${base64(event)}`,
    ]),
    "an answer to an invitation": multipart("alternative", "r1", [text("B has accepted this invitation."), `Content-Type: text/calendar; charset=utf-8; method=REPLY\r\n\r\n${event}`]),
  };
}

function signed(): Readonly<Record<string, string>> {
  const signature = "MIAGCSqGSIb3DQEHAqCAMIACAQExDzANBglghkgBZQMEAgEFADCABgkqhkiG9w0BBwEAAA==";
  return {
    "a signed mail (S/MIME)": multipart("signed; protocol=\"application/pkcs7-signature\"; micalg=sha-256", "----5F0C2A0E", [text(cleanLine), `Content-Type: application/pkcs7-signature; name="smime.p7s"\r\nContent-Transfer-Encoding: base64\r\nContent-Disposition: attachment; filename="smime.p7s"\r\n\r\n${signature}`]),
    "a signed mail (OpenPGP)": multipart("signed; micalg=pgp-sha512; protocol=\"application/pgp-signature\"", "=-=-=", [text(cleanLine), "Content-Type: application/pgp-signature; name=\"signature.asc\"\r\n\r\n-----BEGIN PGP SIGNATURE-----\r\n\r\niQIzBAEBCgAdFiEE\r\n=abcd\r\n-----END PGP SIGNATURE-----"]),
    "a mail with a signature in its text": text(`-----BEGIN PGP SIGNED MESSAGE-----\r\nHash: SHA512\r\n\r\n${cleanLine}\r\n-----BEGIN PGP SIGNATURE-----\r\n\r\niQIzBAEBCgAdFiEE\r\n=abcd\r\n-----END PGP SIGNATURE-----`),
    "an encrypted mail (OpenPGP)": multipart("encrypted; protocol=\"application/pgp-encrypted\"", "e1", ["Content-Type: application/pgp-encrypted\r\n\r\nVersion: 1", "Content-Type: application/octet-stream; name=\"encrypted.asc\"\r\n\r\n-----BEGIN PGP MESSAGE-----\r\n\r\nhQIMA7u7u7u7u7u7\r\n=abcd\r\n-----END PGP MESSAGE-----"]),
    "a signed mail that was forwarded": multipart("mixed", "f1", [text("See the mail below."), `Content-Type: message/rfc822\r\n\r\n${original}\r\nMIME-Version: 1.0\r\n${multipart("signed; protocol=\"application/pgp-signature\"", "s1", [text(cleanLine), "Content-Type: application/pgp-signature\r\n\r\n-----BEGIN PGP SIGNATURE-----\r\n\r\niQIz\r\n-----END PGP SIGNATURE-----"])}`]),
  };
}

const file = (type: string, name: string, content: string): string => `Content-Type: ${type}; name="${name}"\r\nContent-Disposition: attachment; filename="${name}"\r\n${base64(content)}`;

function business(): Readonly<Record<string, string>> {
  const products = Array.from({ length: 60 }, (_, index) =>
    `<td style="padding:8px;font-family:Arial,sans-serif"><a href="https://www.shop.example.org/products/${index}?utm_source=newsletter&amp;utm_medium=email" style="color:#333">Product ${index}</a><br>${index + 9},90 &euro;</td>`);
  const newsletter = `<!DOCTYPE html><html><head><meta charset="utf-8"><style>td{padding:4px}</style></head><body><h1>Our products of this week</h1><table><tr>${products.join("")}</tr></table><p>You get this mail because you are a customer. <a href="https://www.shop.example.org/unsubscribe?id=123">Unsubscribe</a></p></body></html>`;
  const invoice = '<?xml version="1.0" encoding="UTF-8"?>\r\n<Invoice xmlns="urn:oasis:names:specification:ubl:schema:xsd:Invoice-2"><ID>2026-1</ID><Note>Payment within 14 days</Note><PayableAmount currencyID="EUR">119.00</PayableAmount></Invoice>';
  const longName = `Report ${"with a very long name ".repeat(12)}.pdf`;
  const longToken = "x".repeat(1100);
  return {
    "a newsletter in one long line": multipart("alternative", "b1_4f5e", [text("Our products of this week: https://www.shop.example.org/"), `Content-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n${newsletter}`]),
    "a newsletter in quoted-printable": `Content-Type: text/html; charset="utf-8"\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n${newsletter.replaceAll("=", "=3D").replaceAll(/.{70}(?<![=].?)/gu, "$&=\r\n")}`,
    "a mail with a long header line": `List-Unsubscribe: <https://www.shop.example.org/unsubscribe?token=${longToken}>\r\nX-Data: ${longToken}\r\n${text(cleanLine)}`,
    "an order with an invoice": multipart("mixed", "----=_Part_12_345.678", [text("Thank you for your order. Your invoice is in the attachment."), file("application/xml", "invoice.xml", invoice), file("text/xml", "invoice-2.xml", invoice), file("application/pdf", "invoice.pdf", "%PDF-1.4\n%%EOF\n")]),
    "a mail with a picture in the text": multipart("related; type=\"multipart/alternative\"", "----=_NextPart_000_0001_01DC", [multipart("alternative", "----=_NextPart_001_0002_01DC", [text(cleanLine), text(`<html><body><p>${cleanLine}</p><img src="cid:logo@outside.example"></body></html>`, "html; charset=\"us-ascii\"")]), `Content-Type: image/png; name="logo.png"\r\nContent-ID: <logo@outside.example>\r\nContent-Transfer-Encoding: base64\r\n\r\niVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==`]),
    "a mail with the file of Outlook": multipart("mixed", "o1", [text(cleanLine), file("application/ms-tnef", "winmail.dat", "x\u009F>\"\u0001\u0002")]),
    "a file with a long name": multipart("mixed", "n1", [text(cleanLine), `Content-Type: application/pdf;\r\n\tname="${longName.replaceAll(/.{60} /gu, "$&\r\n\t")}"\r\nContent-Disposition: attachment;\r\n${(longName.match(/.{1,60}/gu) ?? []).map((piece, index) => `\tfilename*${index}="${piece}"`).join(";\r\n")}\r\n${base64("%PDF-1.4\n%%EOF\n")}`]),
    "files of a developer": multipart("mixed", "p1", [text(cleanLine), file("text/x-patch", "a.patch", "diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-a\n+b\n"), file("text/x-python", "a.py", "#!/usr/bin/env python\nprint(1)\n"), file("text/x-sql", "a.sql", readFileSync(new URL("people.sql", import.meta.url), "latin1")), file("text/plain", "a.log", "2026-12-28 10:00:00 INFO started\n".repeat(200)), file("application/json", "a.json", "{\"a\": 1}")]),
    "tables": multipart("mixed", "t1", [text(cleanLine), file("text/csv; charset=utf-8", "people.csv", "name,mail,city\r\nA,a@outside.example,Berlin\r\nB,b@b.example,Paris\r\n"), file("text/csv; charset=windows-1252", "prices.csv", "Name;Preis;Ort\r\nK\u00E4se;4,50 \u0080;K\u00F6ln\r\n"), file("text/csv; charset=utf-16", "table.csv", `\u00FF\u00FE${Buffer.from("a\tb\tc\r\n1\t2\t3\r\n", "utf16le").toString("latin1")}`)]),
    "contacts": multipart("mixed", "k1", [text(cleanLine), file("text/x-vcard; charset=utf-8", "a.vcf", "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:A Person\r\nADR;TYPE=work:;;Main Street 1;Berlin;;10115;Germany\r\nURL:https://www.outside-shop.example.org/\r\nEND:VCARD\r\n")]),
    "a digest of a mailing list": multipart("digest", "g1", [`\r\n${original}\r\n\r\n${cleanLine}`, `\r\n${originalMultipart}\r\n\r\n--inner\r\nContent-Type: text/plain\r\n\r\n${cleanLine}\r\n--inner--`]),
    "a cited mail": text(`On Monday, A wrote:\r\n> --D1\r\n> Content-Type: text/plain\r\n>\r\n> ${cleanLine}\r\n\r\nThank you.\r\n-- \r\nB`),
  };
}

/** Each message gets `250` at these levels, or it is in the list of known refusals. */
export function normalMail(recipient: string): Message[] {
  const alone = { ...bounces(), ...invitations(), ...signed(), ...business(), ...languageParts(), ...similarForms };
  const messages: Message[] = Object.entries(alone).map(([name, part]) => ({ name: `own/${name}`, text: partAlone(recipient, part), levels: [1, 5, 10] }));
  for (const [name, part] of Object.entries(clearHeaders)) {
    void messages.push({ name: `own/${name}`, text: partAlone(recipient, part(cleanLine)), levels: [1, 5, 10] });
  }
  for (const [name, part] of Object.entries(sameHeaderTwice)) {
    // At the other levels, the points of Rspamd for a repeated header reject the message.
    void messages.push({ name: `own/${name}`, text: partAlone(recipient, part(cleanLine)), levels: [10] });
  }
  for (const [name, parts] of Object.entries(normalParts)) {
    void messages.push({ name: `own/${name}, after a text`, text: partAfterText(recipient, ...parts), levels: [1, 5, 10] });
  }
  // Rspamd has a list of domains whose mail must pass DMARC.
  const fromListedDomain = partAlone(recipient, text(cleanLine)).replace(/^From: .*$/mu, "From: A <a@paypal.com>");
  void messages.push({ name: "own/a mail from a domain on the DMARC list of Rspamd", text: fromListedDomain, levels: [1, 5, 10] });
  void messages.push(
    { name: "own/a text of 25 MiB with many signs", text: manySigns(recipient), levels: [10] },
    { name: "own/a text of 25 MiB with the most readings", text: mostReadings(recipient), levels: [10] },
  );
  return messages;
}
