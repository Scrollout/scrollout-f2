/**
 * Sends one test message by hand: `make send TO=<address> MESSAGE=<name>`.
 * It runs in a test client on the mail network, and prints the replies of the gateway.
 */
import { messageNames, testMessage } from "./messages.ts";
import { send } from "./smtp-client.ts";
import { system } from "./system.ts";

const [recipient = "", wanted = ""] = process.argv.slice(2);
const name = messageNames.find((known) => known === wanted);
if (recipient === "" || name === undefined) {
  void process.stderr.write(`Usage: make send TO=<address> MESSAGE=<${messageNames.join("|")}>\n`);
  process.exit(2);
}
const { text } = await testMessage(name, recipient);
const result = await send({
  host: system.mailAddress,
  from: "sender@outside.example",
  recipients: [recipient],
  message: text,
});
// A refusal is a result, not an error of this program.
void process.stdout.write(`MAIL  ${result.mail}\nRCPT  ${result.recipients.join("\n      ")}\n`);
if (result.data !== undefined) {
  void process.stdout.write(`DATA  ${result.data}\n`);
}
if (result.shutDown !== undefined) {
  void process.stdout.write(`END   ${result.shutDown}\n`);
}
if (result.error !== undefined) {
  void process.stderr.write(`The session ended with an error: ${result.error}\n`);
  process.exitCode = 1;
}
