import assert from "node:assert/strict";
import { mock, test } from "node:test";
import { type Account, provider } from "../lib/accounts.ts";

const account: Account = { name: "admin", password: "a password for this test" };

/** Plays the identity provider: the login gives a token, and the next question gets this answer. Gives all questions. */
function play(answer: Response, login = Response.json({ access_token: "a token for this test" })): Request[] {
  const questions: Request[] = [];
  const answers = [login, answer];
  void mock.method(globalThis, "fetch", async (...question: ConstructorParameters<typeof Request>) => {
    void questions.push(new Request(...question));
    return await Promise.resolve(answers.shift() ?? Response.error());
  });
  return questions;
}

async function textOf(question: Request | undefined): Promise<[string, string, string | null, string] | undefined> {
  return question && [question.method, question.url, question.headers.get("authorization"), await question.text()];
}

void test("the provider gets a question for the realm f2 with the token of the account", async () => {
  const questions = play(Response.json([{ id: "1" }]));
  const answer = await provider("/users?exact=true", "GET", undefined, { as: account });
  assert.deepEqual(await answer.json(), [{ id: "1" }]);
  assert.equal(questions[0]?.url, "https://login.f2.test/realms/master/protocol/openid-connect/token");
  assert.equal(new URLSearchParams(await questions[0].text()).get("username"), "admin");
  assert.deepEqual(await textOf(questions[1]), ["GET", "https://login.f2.test/admin/realms/f2/users?exact=true", "Bearer a token for this test", ""]);
});

void test("the provider gets a body as JSON, also for the realm master", async () => {
  const questions = play(new Response(null, { status: 201 }));
  void await provider("/users", "POST", { enabled: true }, { as: account, realm: "master" });
  assert.deepEqual(await textOf(questions[1]), ["POST", "https://login.f2.test/admin/realms/master/users", "Bearer a token for this test", '{"enabled":true}']);
});

void test("a refused question or a refused login is an error with its status", async () => {
  void play(new Response("no such user", { status: 404 }));
  await assert.rejects(provider("/users/1", "DELETE", undefined, { as: account }), { message: "DELETE /users/1: 404 no such user" });
  const questions = play(new Response(null), new Response(null, { status: 401 }));
  await assert.rejects(provider("/users/1", "DELETE", undefined, { as: account }), { message: "The temporary account cannot log in: 401" });
  assert.equal(questions.length, 1);
});
