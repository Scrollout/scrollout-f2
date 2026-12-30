/** Hostile mail: each form that hides a text, with GTUBE and with a phishing link. */
import { afterManyPoints, hiddenForms, typesNotRead } from "../lib/hidden-text.ts";
import {
  gtubeAsOnlyText, gtubeInLongText, gtubeLine, hiddenText, onlyTextInMail, partAfterText, partAlone, skippedText,
  withoutBlankLine, wrongHeaders, type PartWith,
} from "../lib/mime.ts";
import { largeForms, manySignsInSecondReading, overloads } from "../lib/large-mail.ts";
import type { Level, Message } from "./mail-path.ts";

/** Each message must get a refusal at these levels. */
export function hostileMail(recipient: string): Message[] {
  const texts = {
    gtube: { text: gtubeLine, levels: [1, 5, 10] },
    // The link has 6 points, so only level 1 rejects it.
    link: { text: "Verify your account now: http://admin:secret@203.0.113.7:8443/login", levels: [1] },
  } as const satisfies Readonly<Record<string, { readonly text: string; readonly levels: readonly Level[] }>>;
  const forms: Readonly<Record<string, PartWith>> = {
    ...Object.fromEntries(typesNotRead.map((type) => [`the type ${type}`, (text: string) => `Content-Type: ${type}\r\n\r\n${text}`])),
    ...hiddenText,
    ...skippedText,
    ...wrongHeaders,
    "a mail with only text": onlyTextInMail,
    ...Object.fromEntries(Object.values(hiddenForms).flatMap((group) => Object.entries(group))),
  };
  const messages: Message[] = [
    { name: "hostile/GTUBE as the only text", text: gtubeAsOnlyText(recipient), levels: [1, 5, 10] },
    { name: "hostile/GTUBE in a long text", text: gtubeInLongText(recipient), levels: [1, 5, 10] },
    // A rule in test-rules.lua does not end. The message is spam before the time limit, so it gets a final reply (FR-040).
    { name: "hostile/link, a check that does not end", text: partAlone(recipient, `X-Test-Reply: wait\r\nContent-Type: text/plain\r\n\r\n${texts.link.text}`), levels: texts.link.levels },
  ];
  for (const [kind, { text, levels }] of Object.entries(texts)) {
    void messages.push({ name: `hostile/${kind}, after a rule with many points`, text: afterManyPoints(text), levels });
    for (const [name, part] of Object.entries(forms)) {
      void messages.push(
        { name: `hostile/${kind}, ${name}, in the message`, text: partAlone(recipient, part(text)), levels },
        { name: `hostile/${kind}, ${name}, in a part`, text: partAfterText(recipient, part(text)), levels },
      );
    }
    void messages.push(
      { name: `hostile/${kind}, too many signs in the second reading`, text: manySignsInSecondReading(recipient, text), levels },
      // In a message with one part, Postfix adds the blank line.
      { name: `hostile/${kind}, a part without the blank line`, text: partAfterText(recipient, withoutBlankLine(text)), levels },
    );
    for (const [name, build] of Object.entries({ ...largeForms, ...overloads })) {
      void messages.push({ name: `hostile/${kind}, ${name}`, text: build(recipient, text), levels });
    }
  }
  return messages;
}
