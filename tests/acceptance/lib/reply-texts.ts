/** The replies of contracts/smtp-replies.md. */
export const accepted = /^250 2\.0\.0 /u;
export const gtube = "550 5.7.1 Gtube pattern";
export const spam = "550 5.7.1 Spam message rejected";
export const tooComplex = "550 5.7.1 Message too complex to check";
export const gtubeOrTooComplex = /^550 5\.7\.1 (?:Gtube pattern|Message too complex to check)$/u;
export const spamOrTooComplex = /^550 5\.7\.1 (?:Spam message rejected|Message too complex to check)$/u;
export const relayDenied = /^550 5\.7\.1 .*Relay access denied$/u;
export const badSyntax = "501 5.1.3 Bad recipient address syntax";
export const tryAgain = /^451 4\.3\.0 (?:.*: )?Service unavailable - try again later$/u;
/** The connection then closes, so the client starts a new session. */
export const closing = /^421 4\.3\.0 Service unavailable - try again later$/u;
export const noSettings = /^451 4\.3\.0 (?:Settings not available|(?:.*: )?Service unavailable - try again later)$/u;
