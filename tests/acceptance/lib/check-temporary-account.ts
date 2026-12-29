import { logInToProvider, temporaryAccount } from "./accounts.ts";

// Without this check, each test that needs an account fails with the same message.
const answer = await logInToProvider(await temporaryAccount());
if (!answer.ok) {
  console.error(`The temporary account of Keycloak cannot log in: ${answer.status}. The tests create their accounts with it.
If a person deleted it: run "make remove", then "make start". This deletes all settings, accounts and messages.`);
  process.exitCode = 1;
}
