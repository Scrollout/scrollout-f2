import assert from "node:assert/strict";
import { mock, test } from "node:test";
import { type Change, type DomainSettings, SettingsApi } from "../lib/settings-api.ts";

const settings: DomainSettings = { nextHop: "next-hop-1.f2.test:1025", spamLevel: 5 };

function changeWith(result: Change["result"], reason?: string): Change {
  const actor = { issuer: "https://login.f2.test", subject: "1", name: "admin" };
  return {
    revision: 7, changedAt: "2026-12-26T14:00:00Z", actor, domain: "a.example", action: "add", newValues: settings, result, ...(reason === undefined ? {} : { reason }),
  };
}

/** Plays the settings API: each question gets the next answer. Gives all questions. */
function play(...answers: readonly Response[]): Request[] {
  const questions: Request[] = [];
  const left = [...answers];
  void mock.method(globalThis, "fetch", async (...question: ConstructorParameters<typeof Request>) => {
    void questions.push(new Request(...question));
    return await Promise.resolve(left.shift() ?? Response.error());
  });
  return questions;
}

const notFound = (): Response => new Response(null, { status: 404 });
const stored = (): Response => new Response(null, { status: 202, headers: { location: "/domains/a.example/changes/7" } });
const api = new SettingsApi("a-token");

void test("a new domain is stored only if it is not there, and the answer is the applied change", async () => {
  const questions = play(notFound(), stored(), Response.json(changeWith("waiting")), Response.json(changeWith("applied")));
  assert.deepEqual(await api.apply("a.example", settings), changeWith("applied"));
  assert.deepEqual(questions.map(({ method, url }) => `${method} ${url}`), [
    "GET https://api.f2.test/domains/a.example",
    "PUT https://api.f2.test/domains/a.example",
    "GET https://api.f2.test/domains/a.example/changes/7",
    "GET https://api.f2.test/domains/a.example/changes/7",
  ]);
  const put = questions[1];
  assert.equal(put?.headers.get("if-none-match"), "*");
  assert.equal(put.headers.get("if-match"), null);
  assert.equal(put.headers.get("authorization"), "Bearer a-token");
  assert.deepEqual(await put.json(), settings);
});

void test("a known domain is changed only if it still has the version that was read", async () => {
  const questions = play(Response.json(settings, { headers: { etag: '"6"' } }), stored(), Response.json(changeWith("applied")));
  assert.deepEqual(await api.apply("a.example", settings), changeWith("applied"));
  assert.equal(questions[1]?.headers.get("if-match"), '"6"');
  assert.equal(questions[1].headers.get("if-none-match"), null);
});

void test("a refused change and a failed change are errors with their reason", async () => {
  void play(notFound(), new Response("wrong next hop", { status: 422 }));
  await assert.rejects(api.apply("a.example", settings), { message: "PUT a.example: 422 wrong next hop" });
  void play(notFound(), stored(), Response.json(changeWith("failed", "cannotStoreRevision")));
  await assert.rejects(api.apply("a.example", settings), { message: "a.example: failed cannotStoreRevision" });
});
