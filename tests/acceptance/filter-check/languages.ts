/** The same clean text in many languages and character sets. */
import { execFileSync } from "node:child_process";
import { base64, calendar } from "../lib/mime.ts";

interface Language {
  readonly text: string;
  readonly charsets: readonly string[];
}

/** RFC 1843: two bytes with 7 bits for each character, between "~{" and "~}". */
function hz(bytes: Buffer): Buffer {
  return Buffer.from(bytes.toString("latin1").replaceAll(/[\u0080-\u00FF]+/gu, (characters) =>
    `~{${Buffer.from(characters, "latin1").map((byte) => byte - 0x80).toString()}~}`), "latin1");
}

function encode(text: string, charset: string): string {
  /** Names that iconv does not know. */
  const names: Readonly<Record<string, string>> = {
    "ansi_x3.4-1968": "us-ascii",
    "hz-gb-2312": "gbk",
    "ibm850": "cp850",
    "ibm866": "cp866",
    "iso-646-us": "us-ascii",
    "iso-8859-8-i": "iso-8859-8",
    "ks_c_5601-1987": "cp949",
    "windows-31j": "cp932",
    "windows-874": "cp874",
  };
  const bytes = execFileSync("iconv", ["--from-code=utf-8", `--to-code=${names[charset] ?? charset}`], { input: text });
  return (charset === "hz-gb-2312" ? hz(bytes) : bytes).toString("latin1");
}

/** Each text as plain text, as HTML and as a calendar. Text without an encoding is only possible with bytes that keep the lines. */
export function languageParts(): Record<string, string> {
  /** Each text says: "Hello, the meeting starts at ten. Please bring your notes and the plan for next week." */
  const languages: Readonly<Record<string, Language>> = {
    English: { text: "Hello, the meeting starts at ten. Please bring your notes and the plan for next week.", charsets: ["us-ascii", "utf-8", "iso-8859-1", "utf-7", "iso-646-us", "ansi_x3.4-1968"] },
    German: { text: "Guten Tag, die Besprechung beginnt um zehn Uhr. Bitte bringen Sie Ihre Notizen und den Plan für die nächste Woche mit.", charsets: ["utf-8", "iso-8859-1", "iso-8859-15", "windows-1252", "macintosh", "ibm850"] },
    French: { text: "Bonjour, la réunion commence à dix heures. Merci d'apporter vos notes et le plan de la semaine prochaine.", charsets: ["utf-8", "iso-8859-1", "windows-1252", "utf-7"] },
    Romanian: { text: "Bună ziua, întâlnirea începe la ora zece. Vă rugăm să aduceți notițele și planul pentru săptămâna viitoare.", charsets: ["utf-8", "iso-8859-16"] },
    Polish: { text: "Dzień dobry, spotkanie zaczyna się o dziesiątej. Proszę przynieść notatki i plan na przyszły tydzień.", charsets: ["utf-8", "iso-8859-2", "windows-1250"] },
    Turkish: { text: "Merhaba, toplantı saat onda başlıyor. Lütfen notlarınızı ve gelecek haftanın planını getirin.", charsets: ["utf-8", "iso-8859-9", "windows-1254"] },
    Lithuanian: { text: "Laba diena, susitikimas prasideda dešimtą valandą. Prašome atsinešti užrašus ir kitos savaitės planą.", charsets: ["utf-8", "iso-8859-13", "windows-1257"] },
    Greek: { text: "Καλημέρα, η συνάντηση αρχίζει στις δέκα. Παρακαλώ φέρτε τις σημειώσεις σας και το πρόγραμμα της επόμενης εβδομάδας.", charsets: ["utf-8", "iso-8859-7", "windows-1253"] },
    Russian: { text: "Здравствуйте, встреча начинается в десять часов. Пожалуйста, принесите свои записи и план на следующую неделю.", charsets: ["utf-8", "koi8-r", "windows-1251", "iso-8859-5", "ibm866"] },
    Ukrainian: { text: "Добрий день, зустріч починається о десятій. Будь ласка, принесіть свої нотатки та план на наступний тиждень.", charsets: ["utf-8", "koi8-u", "windows-1251"] },
    Hebrew: { text: "שלום, הפגישה מתחילה בעשר. נא להביא את הרשימות ואת התוכנית לשבוע הבא.", charsets: ["utf-8", "iso-8859-8", "windows-1255", "iso-8859-8-i"] },
    Arabic: { text: "مرحبا، يبدأ الاجتماع في الساعة العاشرة. يرجى إحضار ملاحظاتكم وخطة الأسبوع القادم.", charsets: ["utf-8", "iso-8859-6", "windows-1256"] },
    Thai: { text: "สวัสดี ประชุมเริ่มเวลาสิบโมง กรุณานำบันทึกและแผนงานของสัปดาห์หน้ามาด้วย", charsets: ["utf-8", "tis-620", "windows-874", "iso-8859-11"] },
    Vietnamese: { text: "Xin chào, cuộc họp bắt đầu lúc mười giờ. Vui lòng mang theo ghi chú và kế hoạch cho tuần tới.", charsets: ["utf-8", "windows-1258"] },
    Hindi: { text: "नमस्ते, बैठक दस बजे शुरू होगी। कृपया अपने नोट्स और अगले सप्ताह की योजना साथ लाएँ।", charsets: ["utf-8", "utf-16"] },
    "Chinese, simplified": { text: "您好，会议十点开始。请带上您的笔记和下周的计划。项目经理会介绍新的产品和价格。", charsets: ["utf-8", "gb2312", "gbk", "gb18030", "hz-gb-2312", "utf-16", "utf-16le"] },
    "Chinese, traditional": { text: "您好，會議十點開始。請帶上您的筆記和下週的計劃。專案經理會介紹新的產品和價格。", charsets: ["utf-8", "big5", "big5-hkscs", "utf-7"] },
    Japanese: { text: "こんにちは。会議は十時に始まります。メモと来週の計画をお持ちください。新しい製品の価格表も添付します。", charsets: ["utf-8", "iso-2022-jp", "shift_jis", "euc-jp", "windows-31j", "utf-16"] },
    Korean: { text: "안녕하세요. 회의는 열 시에 시작합니다. 메모와 다음 주 계획을 가져오시기 바랍니다.", charsets: ["utf-8", "euc-kr", "ks_c_5601-1987", "iso-2022-kr"] },
  };
  const parts: Record<string, string> = {};
  for (const [language, { text, charsets }] of Object.entries(languages)) {
    for (const charset of charsets) {
      const lines = `${text}\r\n${text}`;
      const page = `<html><head><meta charset="${charset}"></head><body><p>${text}</p><p>${text}</p></body></html>`;
      const contents = { plain: lines, html: page, calendar: calendar(`SUMMARY:${text}`) };
      for (const [type, content] of Object.entries(contents)) {
        const bytes = encode(content, charset);
        parts[`${language}, ${charset}, ${type}, base64`] = `Content-Type: text/${type}; charset=${charset}\r\n${base64(bytes)}`;
        if (!charset.startsWith("utf-16")) {
          parts[`${language}, ${charset}, ${type}`] = `Content-Type: text/${type}; charset="${charset}"\r\nContent-Transfer-Encoding: 8bit\r\n\r\n${bytes}`;
        }
      }
    }
  }
  return parts;
}
