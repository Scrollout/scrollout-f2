import { setTimeout as sleep } from "node:timers/promises";
import { expect } from "@playwright/test";
import { proxyLines } from "./logs.ts";
import { expectProblem } from "./settings-api.ts";

/** The log of the admin proxy has the ID from `instance` of an error that the proxy made itself. */
export async function expectProxyLog(problem: Record<string, unknown>, line: Record<string, unknown>): Promise<void> {
  const [, id = "none"] = /^urn:uuid:([0-9a-f-]{36})$/u.exec(String(problem["instance"])) ?? [];
  // The proxy writes its log about each 10 seconds.
  await expect
    .poll(async () => (await proxyLines()).filter((entry) => entry["requestId"] === id || entry["errorId"] === id), { timeout: 30_000 })
    .toMatchObject([line]);
}

/** An error of the proxy for a request that reaches no part of F2. */
export async function expectEarlyProblem(answer: Response, status: number, type: string): Promise<void> {
  expect(answer.headers.get("strict-transport-security")).toContain("max-age=31536000");
  expect(answer.headers.get("cache-control")).toBe("no-store");
  expect(answer.headers.get("x-content-type-options")).toBe("nosniff");
  const problem = await expectProblem(answer, status, type);
  expect(Object.keys(problem).toSorted()).toEqual(["instance", "status", "title", "type"]);
  await expectProxyLog(problem, { status });
}

/** Headers of this size in KB, in parts of 1 KB. */
export function headersOf(size: number): Record<string, string> {
  return Object.fromEntries(Array.from({ length: size }, (_, index) => [`x-test-${index}`, "a".repeat(1000)]));
}

/** The page is the same for each cause. So it says nothing about the network behind the proxy. */
export async function expectProxyPage(answer: Response, status = 503, heading = "This page is not available"): Promise<void> {
  expect(answer.status).toBe(status);
  expect(answer.headers.get("content-type")).toBe("text/html; charset=utf-8");
  expect(answer.headers.get("strict-transport-security")).toBe("max-age=31536000; includeSubDomains");
  expect(answer.headers.get("x-content-type-options")).toBe("nosniff");
  expect(answer.headers.get("referrer-policy")).toBe("no-referrer");
  expect(answer.headers.get("cache-control")).toBe("no-store");
  expect(answer.headers.get("content-security-policy")).toContain("default-src 'none'");
  const text = await answer.text();
  expect(text).toMatch(/<html lang="en">/u);
  expect(text).toContain(`<title>${heading} (Scrollout F2)</title>`);
  expect(text).toContain(`<h1>${heading}</h1>`);
  expect(text).not.toMatch(/upstream|connect|reset|envoy/iu);
}

/** Reads each answer to its end, so the connection is free for the next question. */
async function readAnswer(address: string): Promise<{ status: number; headers: Headers; text: string }> {
  const answer = await fetch(address, { redirect: "manual", signal: AbortSignal.timeout(20_000) });
  return { status: answer.status, headers: answer.headers, text: await answer.text() };
}

/** Opens the host again and again until `work` ends, and gives each error of the proxy. */
export async function errorsDuring(address: string, work: Promise<void>): Promise<Response[]> {
  const errors: Response[] = [];
  const state = { isDone: false };
  const end = work.finally(() => {
    state.isDone = true;
  });
  const ask = async (): Promise<void> => {
    while (!state.isDone) {
      // oxlint-disable-next-line no-await-in-loop -- each question comes after the answer before it.
      const { status, headers, text } = await readAnswer(address);
      // Keycloak itself says this for some seconds at its start.
      if (status >= 500 && !text.startsWith("Bootstrap in progress.")) {
        void errors.push(new Response(text, { status, headers }));
      }
      // oxlint-disable-next-line no-await-in-loop -- a pause, as a person makes one.
      await sleep(20);
    }
  };
  void await Promise.all([end, ...Array.from({ length: 4 }, ask)]);
  return errors;
}
